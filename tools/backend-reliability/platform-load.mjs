import { randomUUID } from 'node:crypto';
import { writeFile } from 'node:fs/promises';
import { setTimeout as sleep } from 'node:timers/promises';

const [profile, rateValue, durationValue, output] = process.argv.slice(2);
const rate = Number(rateValue);
const duration = Number(durationValue);
if (!['isolated', 'perimeter'].includes(profile) || !output || !Number.isInteger(rate) || rate < 1 ||
    rate > 500 || !Number.isInteger(duration) || duration < 1) {
    throw new Error('Usage: platform-load.mjs isolated|perimeter RPS SECONDS_PER_OPERATION OUTPUT');
}

const gateway = 18080;
const restaurant = 'a1000000-0000-4000-8000-000000000004';
const restaurantPath = '/restaurants/' + restaurant;
let access;

async function request(port, path, method = 'GET', body, extraHeaders = {}) {
    const headers = { ...extraHeaders };
    if (access) headers.Authorization = 'Bearer ' + access;
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    return fetch('http://127.0.0.1:' + port + path, {
        method, headers, body: JSON.stringify(body), signal: AbortSignal.timeout(4000), redirect: 'error',
    });
}

async function fixture(path, method = 'GET', body, accepted = [200], headers = {}) {
    const response = await request(gateway, path, method, body, headers);
    const raw = await response.text();
    if (!accepted.includes(response.status)) {
        throw new Error('Fixture HTTP ' + response.status + ' on ' + method + ' ' + path.split('/').slice(0, 3).join('/'));
    }
    return raw ? JSON.parse(raw) : null;
}

const session = await fixture('/auth/login', 'POST', {
    phone: process.env.BE_TEST_PHONE || '+79990000000',
    password: process.env.BE_TEST_PASSWORD || '123456',
});
access = session.accessToken;
const menu = await fixture(restaurantPath + '/menu');
const item = menu.categories.flatMap(category => category.items).find(item => item.available && !item.modifiers?.length);
if (!item) throw new Error('No available menu item');
const cart = await fixture('/carts', 'POST', { restaurantId: restaurant }, [201]);
await fixture('/carts/' + cart.id + '/items', 'PUT', { items: [{ menuItemId: item.id, quantity: 1 }] });
const priced = await fixture('/carts/' + cart.id + '/fulfillment', 'PUT', {
    type: 'delivery', address: { raw: 'BE test fixture', location: { lat: 59.94, lon: 30.33 } },
});
const order = await fixture('/orders', 'POST', {
    cartId: cart.id, paymentMethod: 'online_card', expectedTotal: priced.total,
}, [201], { 'Idempotency-Key': randomUUID() });
const orderPath = '/orders/' + order.id;

async function ready(path) {
    for (let attempt = 0; attempt < 30; attempt++) {
        const response = await request(gateway, path);
        await response.arrayBuffer();
        if (response.status === 200) return;
        if (response.status !== 404) break;
        await sleep(500);
    }
    throw new Error('Fixture did not reach ready state for ' + path.split('/').at(-1));
}
await ready(orderPath + '/payment-methods');
await fixture(orderPath + '/payments', 'POST', { method: 'online_card' }, [201], { 'Idempotency-Key': randomUUID() });
await ready(orderPath + '/delivery');

const operations = [
    ['gateway', 18080, '/restaurants'],
    ['auth-jwks', 18081, '/auth/.well-known/jwks.json'],
    ['restaurant', 18082, '/restaurants'],
    ['menu', 18083, restaurantPath + '/menu'],
    ['orders', 18084, orderPath],
    ['payment', 18085, orderPath + '/payment-methods'],
    ['loyalty', 18086, '/promotions?restaurantId=' + restaurant],
    ['delivery', 18087, orderPath + '/delivery'],
    ['notification', 18088, '/notifications/device-tokens', 'POST', { platform: 'fcm', token: 'be-' + randomUUID() }],
];

async function load([name, port, path, method, body]) {
    const offered = rate * duration;
    const started = performance.now();
    const samples = [];
    const inFlight = new Set();
    let dropped = 0;
    for (let i = 0; i < offered; i++) {
        const scheduled = i * 1000 / rate;
        const delay = scheduled - (performance.now() - started);
        if (delay > 0) await sleep(delay);
        if (inFlight.size >= 64 || performance.now() - started >= duration * 1000) {
            dropped++;
            continue;
        }
        const begin = performance.now();
        const running = (async () => {
            let code = 0;
            let error = '';
            try {
                const response = await request(profile === 'perimeter' ? gateway : port, path, method, body);
                code = response.status;
                await response.arrayBuffer();
            } catch (e) {
                error = e.name;
            }
            samples.push({ code, error, ms: performance.now() - begin, scheduling_ms: begin - started - scheduled });
        })();
        inFlight.add(running);
        void running.finally(() => inFlight.delete(running));
    }
    await Promise.all(inFlight);
    const latencies = samples.map(sample => sample.ms).sort((a, b) => a - b);
    const p = q => latencies[Math.ceil(q * latencies.length) - 1] ?? null;
    const counts = {};
    for (const { code } of samples) counts[code] = (counts[code] || 0) + 1;
    const summary = {
        operation: name, offered, dropped, responses: samples.length, http: counts,
        rps: samples.length / Math.max(duration, (performance.now() - started) / 1000),
        p50_ms: p(.5), p95_ms: p(.95), p99_ms: p(.99),
    };
    console.log(JSON.stringify(summary));
    return { summary, samples };
}

const operationsForProfile = profile === 'isolated' ? operations : operations.filter(([name]) => name !== 'auth-jwks');
const results = [];
const at = new Date().toISOString();
for (const operation of operationsForProfile) results.push(await load(operation));
await writeFile(output, JSON.stringify({ at, profile, offered_rps: rate, seconds_per_operation: duration, results }) + '\n', { flag: 'wx' });
