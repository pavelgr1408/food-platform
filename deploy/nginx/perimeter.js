import fs from 'fs';

const routes = JSON.parse(fs.readFileSync('/etc/nginx/routes.json', 'utf8'))
    .map(route => {
        const pattern = route.pattern.split(' ');
        const segments = pattern[1].split('/');
        const match = segments.map(segment => {
            if (segment.startsWith('{') && segment.endsWith('}')) {
                return '[A-Za-z0-9_~-][A-Za-z0-9._~-]*';
            }
            return segment.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
        }).join('/');
        route.method = pattern[0];
        route.match = new RegExp('^' + match + '$');
        route.specificity = segments.map(s => s.startsWith('{') ? '0' : '1').join('');
        return route;
    }).sort((a, b) => (a.specificity < b.specificity) - (a.specificity > b.specificity));

function requestPath(r) {
    const uri = r.variables.request_uri.split('?')[0];
    const web = r.variables.edge_spa !== '';
    if (web && (uri === '/api' || uri.startsWith('/api/'))) {
        return uri.slice(4) || '/';
    }
    return web ? null : uri;
}

function routeFor(r, path) {
    const method = r.method === 'HEAD' ? 'GET' : r.method;
    return routes.find(route => route.method === method && route.match.test(path));
}

const errors = {
    401: ['UNAUTHORIZED', 'Authentication required or invalid token'],
    403: ['FORBIDDEN', 'Insufficient permissions'],
    404: ['ROUTE_NOT_FOUND', 'No such route'],
    413: ['PAYLOAD_TOO_LARGE', 'Request body is too large'],
    429: ['RATE_LIMITED', 'Request rate exceeded'],
    502: ['UPSTREAM_UNAVAILABLE', 'Upstream service is unavailable'],
    503: ['AUTH_UNAVAILABLE', 'Authorization service is unavailable'],
    504: ['UPSTREAM_TIMEOUT', 'Upstream service timed out'],
};

function problem(r, status) {
    const error = errors[status];
    r.headersOut['Content-Type'] = 'application/problem+json';
    if (status === 401) {
        r.headersOut['WWW-Authenticate'] = 'Bearer error="invalid_token"';
    }
    if (status === 429) {
        r.headersOut['Retry-After'] = '2';
    }
    r.return(status, JSON.stringify({
        type: 'about:blank', title: error[1], status, code: error[0],
    }));
}

function nginxError(r) {
    problem(r, Number(r.variables.problem_status));
}

function preflight(r) {
    if (r.variables.edge_origin) {
        r.headersOut['Access-Control-Allow-Methods'] = 'GET, POST, PUT, DELETE, OPTIONS';
        r.headersOut['Access-Control-Allow-Headers'] =
            'Authorization, Content-Type, Idempotency-Key, If-None-Match, X-Request-Id';
        r.headersOut['Access-Control-Max-Age'] = '600';
    }
    r.return(204);
}

async function dispatch(r) {
    const path = requestPath(r);
    if (path === null) {
        if (r.uri.startsWith('/api/') || r.uri === '/api' || r.uri.startsWith('/webhooks/')) {
            problem(r, 404);
            return;
        }
        r.internalRedirect('@spa');
        return;
    }
    if ((r.method === 'GET' || r.method === 'HEAD') && ['/health', '/health/', '/healthz'].includes(path)) {
        r.return(200, '{"status":"OK"}');
        return;
    }
    if ((r.method === 'GET' || r.method === 'HEAD') && path === '/actuator/health') {
        r.return(200, '{"status":"UP","components":{"nginx":{"status":"UP"}}}');
        return;
    }
    if (r.method === 'OPTIONS') {
        preflight(r);
        return;
    }
    const route = routeFor(r, path);
    if (!route) {
        problem(r, 404);
        return;
    }

    const tokenPresent = (r.headersIn.Authorization || '').trim() !== '';
    if (route.access === 'required' && !tokenPresent) {
        problem(r, 401);
        return;
    }
    if (route.access !== 'public' && tokenPresent) {
        let reply;
        try {
            const args = 'roles=' + (route.roles || []).join(',') + '&sensitive=' + (route.sensitive ? '1' : '0');
            reply = await r.subrequest('/_perimeter_auth', { method: 'GET', args });
        } catch (e) {
            problem(r, 503);
            return;
        }
        if (reply.status === 401 || reply.status === 403) {
            problem(r, reply.status);
            return;
        }
        const subject = reply.headersOut['X-Perimeter-Subject'];
        if (reply.status !== 204 || !subject || !/^[0-9a-f-]{36}$/.test(subject)) {
            problem(r, 503);
            return;
        }
        r.variables.verified_subject = subject;
    }
    if (route.limit === 'auth') {
        r.variables.auth_limit_key = r.variables.remote_addr;
    }
    r.variables.upstream_service = route.upstream;
    const uri = r.variables.request_uri;
    r.variables.upstream_uri = r.variables.edge_spa ? uri.slice(4) : uri;
    r.internalRedirect('@backend');
}

// Shared across workers. Only contract route templates and bounded method/status
// values become keys. The log phase includes requests rejected by NGINX itself.
const buckets = [0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10];
const methods = ['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS', 'CONNECT', 'TRACE'];
function observe(r) {
    try {
        const path = requestPath(r);
        const route = path === null ? null : routeFor(r, path);
        const method = methods.includes(r.method) ? r.method : 'OTHER';
        const health = ['/health', '/health/', '/healthz', '/actuator/health'];
        const endpoint = route ? route.pattern : (path === null ? 'spa' : (health.includes(path) ? path : 'unmatched'));
        const code = Number(r.variables.status);
        const status = code >= 100 && code <= 599 ? String(code) : 'other';
        const elapsed = Number(r.variables.request_time);
        const key = method + '|' + endpoint;
        const dict = ngx.shared.edge_metrics;
        dict.incr('count|' + key + '|' + status, 1, 0);
        dict.incr('sum|' + key, elapsed, 0);
        const index = buckets.findIndex(bound => elapsed <= bound);
        dict.incr('bucket|' + key + '|' + (index === -1 ? buckets.length : index), 1, 0);
        return 'true';
    } catch (e) {
        r.error('edge metrics collection failed');
        return 'false';
    }
}

function metrics(r) {
    const dict = ngx.shared.edge_metrics;
    const lines = [
        '# HELP http_requests_total Completed HTTP requests.', '# TYPE http_requests_total counter',
    ];
    const histograms = {};
    const keys = dict.keys(100000);
    for (let k = 0; k < keys.length; k++) {
        const key = keys[k];
        const parts = key.split('|');
        const kind = parts[0], method = parts[1], endpoint = parts[2], detail = parts[3];
        const labels = 'service="gateway",method=' + JSON.stringify(method) + ',route=' + JSON.stringify(endpoint);
        const value = dict.get(key);
        if (kind === 'count') {
            lines.push('http_requests_total{' + labels + ',code=' + JSON.stringify(detail) + '} ' + value);
        } else {
            const histogram = histograms[labels] || {sum: 0, counts: new Array(buckets.length + 1).fill(0)};
            if (kind === 'sum') histogram.sum = value;
            else histogram.counts[Number(detail)] = value;
            histograms[labels] = histogram;
        }
    }
    lines.push('# HELP http_request_duration_seconds HTTP request duration.', '# TYPE http_request_duration_seconds histogram');
    const series = Object.keys(histograms);
    for (let k = 0; k < series.length; k++) {
        const labels = series[k];
        const histogram = histograms[labels];
        let count = 0;
        for (let i = 0; i <= buckets.length; i++) {
            count += histogram.counts[i];
            lines.push('http_request_duration_seconds_bucket{' + labels + ',le="' + (i === buckets.length ? '+Inf' : buckets[i]) + '"} ' + count);
        }
        lines.push('http_request_duration_seconds_sum{' + labels + '} ' + histogram.sum);
        lines.push('http_request_duration_seconds_count{' + labels + '} ' + count);
    }
    r.headersOut['Content-Type'] = 'text/plain; version=0.0.4';
    r.return(200, lines.join('\n') + '\n');
}

export default { dispatch, nginxError, observe, metrics };
