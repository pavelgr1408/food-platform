const buckets = [.005, .025, .1, .25, .5, 1, 2, 5, 10];
const results = ['response', 'failure', 'blocked'];
const targets = ['auth-access', 'auth', 'restaurant', 'menu', 'orders', 'payment', 'loyalty', 'delivery', 'notification'];

function zone() {
    return ngx.shared.outbound;
}

function breakerSettings(r) {
    return {
        failures: Number(r.variables.edge_breaker_failures),
        window: Number(r.variables.edge_breaker_window_ms),
        openFor: Number(r.variables.edge_breaker_open_ms),
    };
}

function admit(target) {
    const state = zone();
    const generation = state.get(target + ':open') || 0;
    if (generation === 0) {
        return '0';
    }
    if (Date.now() >= generation && state.add(target + ':probe', generation, 15000)) {
        return String(generation);
    }
    state.incr(target + ':blocked', 1, 0, 3600000);
    return '';
}

function record(r, target, ticket, failed) {
    const state = zone();
    const generation = Number(ticket);
    if ((state.get(target + ':open') || 0) !== generation) {
        return;
    }
    if (generation && !failed) {
        state.delete(target + ':open');
        state.delete(target + ':probe');
        return;
    }
    if (!failed) {
        return;
    }
    const now = Date.now();
    const settings = breakerSettings(r);
    const bucket = Math.floor(now / settings.window);
    if (!generation && state.incr(target + ':failures:' + bucket, 1, 0, settings.window * 2) < settings.failures) {
        return;
    }
    const until = now + settings.openFor;
    const transitioned = generation
        ? state.replace(target + ':open', until, 3600000)
        : state.add(target + ':open', until, 3600000);
    if (transitioned) {
        state.incr(target + ':transitions', 1, 0, 3600000);
        const slot = Math.floor(now / 1000) % 301;
        state.set(target + ':event:' + slot, now / 1000, 300000);
    }
    if (generation) {
        state.delete(target + ':probe');
    }
}

function collect(r, target, ticket, status, seconds) {
    const state = zone();
    const outcome = status >= 500 ? 'failure' : 'response';
    state.incr(target + ':' + outcome, 1, 0, 3600000);
    state.incr(target + ':millis', Math.round(seconds * 1000), 0, 3600000);
    for (let b = 0; b < buckets.length; b++) {
        const bound = buckets[b];
        if (seconds <= bound) {
            state.incr(target + ':bucket:' + bound, 1, 0, 3600000);
        }
    }
    record(r, target, ticket, status >= 500);
}

async function checkAuth(r, args) {
    const target = 'auth-access';
    const ticket = admit(target);
    if (!ticket) {
        return null;
    }
    const started = Date.now();
    for (let attempt = 0; attempt < 2; attempt++) {
        const begin = Date.now();
        let reply;
        try {
            reply = await r.subrequest('/_perimeter_auth', { method: 'GET', args });
        } catch (e) {
            reply = null;
        }
        let status = reply ? reply.status : 502;
        if (status === 204 && !/^[0-9a-f-]{36}$/.test(reply.headersOut['X-Perimeter-Subject'] || '')) {
            status = 502;
            reply = null;
        }
        collect(r, target, ticket, status, (Date.now() - begin) / 1000);
        if (attempt || ticket !== '0' || ![502, 503, 504].includes(status) ||
            zone().get(target + ':open') || Date.now() - started > 950) {
            return reply;
        }
        const retryAfter = reply ? reply.headersOut['Retry-After'] : '';
        const delay = 15 + Math.floor(Math.random() * 25);
        if (retryAfter && (!/^\d+$/.test(retryAfter) || Number(retryAfter) * 1000 > delay)) {
            return reply;
        }
        await new Promise(resolve => setTimeout(resolve, delay));
        if (zone().get(target + ':open')) {
            return reply;
        }
        zone().incr(target + ':retry', 1, 0, 3600000);
    }
    return null;
}

function webhookAdmission(r) {
    const target = r.uri.startsWith('/webhooks/payments/') ? 'payment' : 'delivery';
    const ticket = admit(target);
    r.variables.edge_backend_target = target;
    r.variables.edge_backend_ticket = ticket;
    return ticket ? '1' : '0';
}

function response(r) {
    const target = r.variables.edge_backend_target;
    const ticket = r.variables.edge_backend_ticket;
    const upstreamStatus = r.variables.upstream_status;
    if (!target || !ticket || !upstreamStatus) {
        return;
    }
    const statuses = upstreamStatus.split(',').map(Number);
    const times = (r.variables.upstream_header_time || '').split(',').map(value => Number(value.trim()));
    if (statuses.length > 1) {
        zone().incr(target + ':retry', statuses.length - 1, 0, 3600000);
    }
    for (let i = 0; i < statuses.length; i++) {
        const elapsed = Number.isFinite(times[i]) ? times[i] : Number(r.variables.request_time);
        collect(r, target, ticket, statuses[i], elapsed);
    }
}

function metrics(r) {
    const out = [];
    const state = zone();
    for (let i = 0; i < targets.length; i++) {
        const integration = targets[i];
        const labels = 'service="gateway",integration="' + integration + '"';
        const until = state.get(integration + ':open');
        out.push('circuit_breaker_state{' + labels + '} ' + (until ? (Date.now() < until ? 1 : 2) : 0));
        out.push('circuit_breaker_open_transitions_total{' + labels + '} ' + (state.get(integration + ':transitions') || 0));
        out.push('outbound_http_retries_total{' + labels + '} ' + (state.get(integration + ':retry') || 0));
        let total = 0;
        for (let j = 0; j < results.length; j++) {
            const result = results[j];
            const count = state.get(integration + ':' + result) || 0;
            out.push('outbound_http_attempts_total{' + labels + ',result="' + result + '"} ' + count);
            if (result !== 'blocked') {
                total += count;
            }
        }
        for (let b = 0; b < buckets.length; b++) {
            const bound = buckets[b];
            out.push('outbound_http_attempt_seconds_bucket{' + labels + ',le="' + bound + '"} ' + (state.get(integration + ':bucket:' + bound) || 0));
        }
        out.push('outbound_http_attempt_seconds_bucket{' + labels + ',le="+Inf"} ' + total);
        out.push('outbound_http_attempt_seconds_count{' + labels + '} ' + total);
        out.push('outbound_http_attempt_seconds_sum{' + labels + '} ' + ((state.get(integration + ':millis') || 0) / 1000));
        for (let slot = 0; slot < 301; slot++) {
            const openedAt = state.get(integration + ':event:' + slot);
            if (openedAt) {
                out.push('circuit_breaker_open_event_timestamp_seconds{' + labels + ',slot="' + slot + '"} ' + openedAt);
            }
        }
    }
    r.headersOut['Content-Type'] = 'text/plain; version=0.0.4';
    r.return(200, out.join('\n') + '\n');
}

export default { admit, checkAuth, webhookAdmission, response, metrics };
