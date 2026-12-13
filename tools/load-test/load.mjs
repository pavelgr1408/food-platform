import { randomUUID } from 'node:crypto';
import { mkdir, writeFile } from 'node:fs/promises';
import { setTimeout as sleep } from 'node:timers/promises';

const [mode, output] = process.argv.slice(2);
if (!['smoke', 'limiter', 'main', 'backend'].includes(mode) || !output) {
  throw new Error('Usage: node tools/load-test/load.mjs smoke|limiter|main|backend OUTPUT');
}

const gateway = process.env.FP12_GATEWAY_URL || 'http://127.0.0.1:13080/api';
const target = new URL(gateway);
if (target.protocol !== 'http:' || !['127.0.0.1', 'localhost'].includes(target.hostname)) {
  throw new Error('The load generator requires an isolated local gateway');
}
const restaurantId = 'a1000000-0000-4000-8000-000000000004';
const restaurantPath = '/restaurants/' + restaurantId;
const catalog = '/restaurants?address=' + encodeURIComponent('Санкт-Петербург');
const stages = [];
let stage;
let session;
let buyerToken;
let ownerToken;
let item;
let promotionId;

class RequestError extends Error {}

async function request(ctx, operation, path, { method = 'GET', body, token, key, codes = [200] } = {}) {
  const started = Date.now();
  const begin = performance.now();
  let status = 0;
  let result = 'transport';
  try {
    const headers = {};
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    if (token) headers.Authorization = 'Bearer ' + token;
    if (key) headers['Idempotency-Key'] = randomUUID();
    const response = await fetch(gateway + path, {
      method, headers, body: JSON.stringify(body), signal: AbortSignal.timeout(5000), redirect: 'error',
    });
    status = response.status;
    const raw = await response.text();
    const data = raw ? JSON.parse(raw) : null;
    result = codes.includes(status) ? 'ok' : String(data?.code || status);
    if (result !== 'ok') throw new RequestError(operation + ' HTTP ' + status + ' ' + result);
    return { status, data };
  } catch (error) {
    if (error instanceof RequestError) throw error;
    result = error.name === 'TimeoutError' ? 'timeout' : status ? 'invalid_response' : 'transport';
    throw new RequestError(operation + ' ' + result);
  } finally {
    ctx.requests.push({
      session: ctx.id, operation, started, ended: Date.now(),
      ms: Math.round((performance.now() - begin) * 100) / 100, status, result,
    });
  }
}

async function login(ctx, credentials) {
  return (await request(ctx, 'login', '/auth/login', { method: 'POST', body: credentials })).data;
}

async function prepare() {
  const ctx = { id: -1, requests: [] };
  const { data: menu } = await request(ctx, 'menu', restaurantPath + '/menu');
  item = menu.categories.flatMap(category => category.items).find(entry => entry.available && !entry.modifiers?.length);
  if (!item) throw new Error('No available menu item without modifiers');
  const buyer = await login(ctx, buyerCredentials());
  buyerToken = buyer.accessToken;
  await request(ctx, 'device_register', '/notifications/device-tokens', {
    method: 'POST', token: buyerToken, body: { platform: 'fcm', token: 'fp12-' + randomUUID() }, codes: [201],
  });
  const owner = await login(ctx, {
    phone: process.env.FP12_OWNER_PHONE, password: process.env.FP12_OWNER_PASSWORD,
  });
  ownerToken = owner.accessToken;
  const { data: promotion } = await request(ctx, 'promotion_create', '/promotions', {
    method: 'POST', token: owner.accessToken, key: true, codes: [201],
    body: {
      title: 'FP-12 · 10%', scope: 'local', restaurantId, priority: 1,
      startsAt: new Date(Date.now() - 60000).toISOString(),
      endsAt: new Date(Date.now() + 3600000).toISOString(),
      discount: { type: 'percent', value: 1000 }, conditions: { stackable: false },
    },
  });
  promotionId = promotion.id;
  await request(ctx, 'promotion_activate', '/promotions/' + promotionId + '/activation', {
    method: 'POST', token: owner.accessToken, key: true,
  });
  await sleep(2500);
}

function buyerCredentials() {
  return { phone: process.env.FP12_BUYER_PHONE, password: process.env.FP12_BUYER_PASSWORD };
}

async function checkout(ctx, deliver) {
  const auth = { token: buyerToken };
  const { data: cart } = await request(ctx, 'cart_create', '/carts', {
    ...auth, method: 'POST', body: { restaurantId }, codes: [201],
  });
  const path = '/carts/' + cart.id;
  await request(ctx, 'cart_items', path + '/items', {
    ...auth, method: 'PUT', body: { items: [{ menuItemId: item.id, quantity: 2 }] },
  });
  const body = deliver ? {
    type: 'delivery',
    address: { raw: 'FP-12', location: { lat: 59.94, lon: 30.33 } },
  } : { type: 'pickup' };
  const { data: priced } = await request(ctx, 'cart_fulfillment', path + '/fulfillment', {
    ...auth, method: 'PUT', body,
  });
  const { data: order } = await request(ctx, 'order_create', '/orders', {
    ...auth, method: 'POST', body: { cartId: cart.id, paymentMethod: 'online_card', expectedTotal: priced.total },
    key: true, codes: [201],
  });
  ctx.order = { id: order.id, deliver };
  const orderPath = '/orders/' + order.id;
  await sleep(750);
  let methods;
  for (let attempt = 0; attempt < 5; attempt++) {
    methods = await request(ctx, 'payment_methods', orderPath + '/payment-methods', { ...auth, codes: [200, 404] });
    if (methods.status === 200) break;
    await sleep(500);
  }
  if (methods.status !== 200) throw new RequestError('payment_projection_timeout');
  await request(ctx, 'payment_create', orderPath + '/payments', {
    ...auth, method: 'POST', body: { method: 'online_card' }, key: true, codes: [201],
  });
  if (deliver) {
    await request(ctx, 'delivery_status', orderPath + '/delivery', { ...auth, codes: [200, 404] });
  }
}

async function runSession(ctx, limiterOnly) {
  await request(ctx, 'restaurants', catalog);
  if (limiterOnly) return;
  await request(ctx, 'menu', restaurantPath + '/menu');
  await request(ctx, 'promotions', '/promotions?restaurantId=' + restaurantId);

  if (ctx.id % 10 === 1) {
    const auth = await login(ctx, buyerCredentials());
    await request(ctx, 'refresh', '/auth/refresh', {
      method: 'POST', body: { refreshToken: auth.refreshToken },
    });
  }
  if (ctx.id % 5 === 0) await checkout(ctx, ctx.id % 10 === 0);
}

async function runStage(name, rate, seconds) {
  stage = { name, rate, seconds, started: Date.now(), planned: rate * seconds, dropped: 0, sessions: [], requests: [] };
  stages.push(stage);
  const started = performance.now();
  const active = new Set();
  if (rate === 0) await sleep(seconds * 1000);
  for (let slot = 0; slot < stage.planned; slot++) {
    const due = started + slot * 1000 / rate;
    const delay = due - performance.now();
    if (delay > 0) await sleep(delay);
    if (active.size >= 256 || performance.now() - due > 1000) {
      stage.dropped++;
      continue;
    }
    const ctx = { id: session++, started: Date.now(), requests: stage.requests };
    const pending = runSession(ctx, mode === 'limiter').then(
      () => { ctx.result = 'ok'; },
      error => {
        if (!(error instanceof RequestError)) console.error(error);
        ctx.result = error instanceof RequestError ? error.message : 'scenario_error';
      },
    ).finally(() => {
      active.delete(pending);
      delete ctx.requests;
      ctx.ended = Date.now();
      stage.sessions.push(ctx);
    });
    active.add(pending);
  }
  stage.scheduledUntil = stage.started + seconds * 1000;
  await Promise.all(active);
  stage.finished = Date.now();
  const { requests, sessions, ...info } = stage;
  await writeFile(output + '/' + name + '.json', JSON.stringify({ ...info, sessions, requests }) + '\n');
  console.log(name, 'sessions', sessions.length, 'requests', requests.length, 'failed sessions',
    sessions.filter(entry => entry.result !== 'ok').length);
}

await mkdir(output, { recursive: false });
if (mode !== 'limiter') {
  if (!['BUYER_PHONE', 'BUYER_PASSWORD', 'OWNER_PHONE', 'OWNER_PASSWORD'].every(key => process.env['FP12_' + key])) {
    throw new Error('FP12_BUYER_PHONE, FP12_BUYER_PASSWORD, FP12_OWNER_PHONE and FP12_OWNER_PASSWORD are required');
  }
  await prepare();
  await writeFile(output + '/fixtures.json', JSON.stringify({ restaurantId, itemId: item.id, promotionId }) + '\n');
}

session = 0;
if (mode === 'main') {
  await runStage('baseline', 0, 40);
  await runStage('warmup', 2, 45);
  for (const rate of [4, 10, 20, 35, 50]) await runStage('step-' + rate, rate, 75);
  await runStage('drain', 0, 100);
} else if (mode === 'backend') {
  try {
    await runStage('smoke', 1, 8);
    await runStage('steady', 4, 20);
    for (const rate of [8, 16, 30]) await runStage('ramp-' + rate, rate, 10);
    await runStage('stress', 50, 10);
    await runStage('spike', 75, 4);
    await runStage('recovery', 4, 10);
    await runStage('short-soak', 4, 60);
  } finally {
    await request({ id: -1, requests: [] }, 'promotion_complete', '/promotions/' + promotionId + '/completion', {
      method: 'POST', token: ownerToken,
    });
  }
} else if (mode === 'smoke') {
  await runStage('smoke', 1, 11);
  if (stage.sessions.some(entry => entry.result !== 'ok')) process.exitCode = 1;
} else {
  await runStage('limiter', 70, 30);
}
