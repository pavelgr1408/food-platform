import { randomUUID, sign } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { setTimeout as sleep } from 'node:timers/promises';

const [base, profile, rpsValue, durationValue, output] = process.argv.slice(2);
const rps = Number(rpsValue);
const duration = Number(durationValue);
if (!base || !['hit', 'miss', 'mixed', 'expiry'].includes(profile) || !output ||
    !Number.isInteger(rps) || rps < 1 || rps > 1000 ||
    !Number.isInteger(duration) || duration < 1) {
    throw new Error('Usage: auth-load.mjs BASE hit|miss|mixed|expiry RPS SECONDS OUTPUT');
}
const url = new URL(base);
if (url.protocol !== 'http:' || !['127.0.0.1', 'localhost'].includes(url.hostname)) {
    throw new Error('Use an isolated local auth service');
}

async function post(path, body, timeout = 2000) {
    return fetch(new URL(path, url), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
        signal: AbortSignal.timeout(timeout),
        redirect: 'error',
    });
}

const login = await post('/auth/login', {
    phone: process.env.BE_TEST_PHONE || '+79990000000',
    password: process.env.BE_TEST_PASSWORD || '123456',
}, 10000);
if (!login.ok) throw new Error('Cannot create test session (HTTP ' + login.status + ')');
const { accessToken } = await login.json();
const [header, encodedClaims] = accessToken.split('.');
const claims = JSON.parse(Buffer.from(encodedClaims, 'base64url'));
const key = profile === 'hit' ? null : await readFile(process.env.BE_TEST_KEY);
const expiry = Math.floor(Date.now() / 1000) + 4;
const offered = rps * duration;
const signedTokens = Array.from({ length: offered }, (_, index) => {
    if (profile === 'hit' || (profile === 'mixed' && index % 5 !== 0)) return accessToken;
    const tokenClaims = { ...claims, jti: randomUUID(), ...(profile === 'expiry' ? { exp: expiry } : {}) };
    const unsigned = header + '.' + Buffer.from(JSON.stringify(tokenClaims)).toString('base64url');
    return unsigned + '.' + sign('RSA-SHA256', Buffer.from(unsigned), key).toString('base64url');
});
if (profile === 'expiry' && Date.now() >= expiry * 1000) {
    throw new Error('Fixture generation consumed the expiry interval. Lower RPS or shorten the profile.');
}
if (profile !== 'expiry') {
    for (let i = 0; i < 2; i++) {
        const response = await post('/auth/introspect', { token: accessToken });
        if (!(await response.json()).active) throw new Error('Warm-up token was rejected');
    }
}

const samples = [];
const inFlight = new Set();
const durationMs = duration * 1000;
const started = performance.now();
const at = new Date().toISOString();
let dropped = 0;
let peakConcurrency = 0;

async function request(index, scheduledMs) {
    const begin = performance.now();
    let code = 0;
    let active = false;
    let error = '';
    try {
        const response = await post('/auth/introspect', { token: signedTokens[index] });
        code = response.status;
        const body = await response.json();
        active = body.active === true;
    } catch (e) {
        error = e.name;
    }
    samples.push({
        start_ms: begin - started, scheduling_delay_ms: begin - started - scheduledMs,
        latency_ms: performance.now() - begin, code, active, error,
    });
}

for (let index = 0; index < offered; index++) {
    const scheduledMs = index * 1000 / rps;
    const delay = scheduledMs - (performance.now() - started);
    if (delay > 0) await sleep(delay);
    if (performance.now() - started >= durationMs || inFlight.size >= 64) {
        dropped++;
        continue;
    }
    const running = request(index, scheduledMs);
    inFlight.add(running);
    peakConcurrency = Math.max(peakConcurrency, inFlight.size);
    void running.finally(() => inFlight.delete(running));
}
await Promise.all(inFlight);

const latency = samples.map(sample => sample.latency_ms).sort((a, b) => a - b);
const quantile = p => latency[Math.max(0, Math.ceil(p * latency.length) - 1)] ?? null;
const technical = samples.filter(sample => sample.error || sample.code < 200 || sample.code >= 500).length;
const summary = {
    at, profile, offered_rps: rps, duration_s: duration, offered, dropped,
    responses: samples.length, active: samples.filter(sample => sample.active).length,
    inactive: samples.filter(sample => sample.code === 200 && !sample.active).length,
    technical, achieved_rps: samples.length / Math.max(duration, (performance.now() - started) / 1000),
    peak_concurrency: peakConcurrency, p50_ms: quantile(.50), p95_ms: quantile(.95), p99_ms: quantile(.99),
};
await writeFile(output, JSON.stringify({ summary, samples }) + '\n', { flag: 'wx' });
console.log(JSON.stringify(summary));
