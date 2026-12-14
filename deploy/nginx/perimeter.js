import fs from 'fs';
import resilience from '/etc/nginx/resilience.js';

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
        const args = 'roles=' + (route.roles || []).join(',') + '&sensitive=' + (route.sensitive ? '1' : '0');
        const reply = await resilience.checkAuth(r, args);
        if (!reply) {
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
    const ticket = resilience.admit(route.upstream);
    if (!ticket) {
        problem(r, 502);
        return;
    }
    r.variables.edge_backend_target = route.upstream;
    r.variables.edge_backend_ticket = ticket;
    const safeRead = (r.method === 'GET' || r.method === 'HEAD') && ticket === '0';
    r.internalRedirect(safeRead ? '@backend_read' : '@backend');
}

export default { dispatch, nginxError };
