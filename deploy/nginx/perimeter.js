import fs from 'fs';

const routes = JSON.parse(fs.readFileSync('/etc/nginx/routes.json', 'utf8'))
    .map(route => {
        const [method, path] = route.pattern.split(' ');
        const segments = path.split('/');
        const match = segments.map(segment => {
            if (segment.startsWith('{') && segment.endsWith('}')) {
                return '[A-Za-z0-9_~-][A-Za-z0-9._~-]*';
            }
            return segment.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
        }).join('/');
        return { ...route, method, match: new RegExp('^' + match + '$'),
                 specificity: segments.map(s => s.startsWith('{') ? '0' : '1').join('') };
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

function authLimitKey(r) {
    const path = requestPath(r);
    const route = path && routeFor(r, path);
    return route && route.limit === 'auth' ? r.variables.remote_addr : '';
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
    const [code, title] = errors[status];
    r.headersOut['Content-Type'] = 'application/problem+json';
    if (status === 401) {
        r.headersOut['WWW-Authenticate'] = 'Bearer error="invalid_token"';
    }
    if (status === 429) {
        r.headersOut['Retry-After'] = '2';
    }
    r.return(status, JSON.stringify({
        type: 'about:blank', title, status, code, requestId: r.variables.edge_request_id,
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
    r.variables.upstream_service = route.upstream;
    const uri = r.variables.request_uri;
    r.variables.upstream_uri = r.variables.edge_spa ? uri.slice(4) : uri;
    r.internalRedirect('@backend');
}

export default { authLimitKey, dispatch, nginxError };
