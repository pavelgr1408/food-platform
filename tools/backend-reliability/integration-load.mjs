import { randomBytes, randomUUID } from 'node:crypto';
import { writeFile } from 'node:fs/promises';
import { performance } from 'node:perf_hooks';
import { setTimeout as sleep } from 'node:timers/promises';

const [profile, countArg, intervalArg, output] = process.argv.slice(2);
const count = Number(countArg);
const intervalMs = Number(intervalArg);
if (!['pos', 'guest', 'courier', 'push'].includes(profile) || !output ||
    !Number.isInteger(count) || count < 1 || count > 300 ||
    !Number.isInteger(intervalMs) || intervalMs < 250 || intervalMs > 30000) {
  throw new Error('Usage: integration-load.mjs pos|guest|courier|push SESSIONS INTERVAL_MS OUTPUT');
}

const gateway = 'http://127.0.0.1:18080';
const restaurantId = 'a1000000-0000-4000-8000-000000000004';
const samples = [];

async function request(operation, path, { method = 'GET', body, token, cookie, key, codes = [200] } = {}) {
  const started = Date.now();
  const begin = performance.now();
  const requestId = randomUUID();
  let status = 0;
  let ok = false;
  try {
    const headers = { 'X-Request-Id': requestId };
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    if (token) headers.Authorization = 'Bearer ' + token;
    if (cookie) headers.Cookie = cookie;
    if (key) headers['Idempotency-Key'] = randomUUID();
    const response = await fetch(gateway + path, {
      method, headers, body: JSON.stringify(body), signal: AbortSignal.timeout(5000), redirect: 'error',
    });
    status = response.status;
    const raw = await response.text();
    if (!codes.includes(status)) throw new Error(operation + ' HTTP ' + status);
    const data = raw ? JSON.parse(raw) : null;
    ok = true;
    return { data, status, cookie: response.headers.getSetCookie()[0]?.split(';')[0] };
  } finally {
    samples.push({ operation, requestId, started, ms: performance.now() - begin, status, ok });
  }
}

async function poll(operation, path, auth, predicate) {
  for (let attempt = 0; attempt < 60; attempt++) {
    const result = await request(operation, path, { ...auth, codes: [200, 404] });
    if (result.status === 200 && predicate(result.data)) return result.data;
    await sleep(500);
  }
  throw new Error(operation + ' did not converge');
}

async function login(role) {
  const phone = process.env['BE_' + role + '_PHONE'];
  const password = process.env['BE_' + role + '_PASSWORD'];
  if (!phone || !password) throw new Error('Missing local fixture for ' + role);
  return (await request('login', '/auth/login', { method: 'POST', body: { phone, password } })).data.accessToken;
}

const { data: menu } = await request('menu', '/restaurants/' + restaurantId + '/menu');
const item = menu.categories.flatMap(category => category.items).find(entry => entry.available && !entry.modifiers?.length);
if (!item) throw new Error('No available menu item without modifiers');
const token = profile === 'guest' ? undefined : await login(profile === 'pos' ? 'STAFF' : 'BUYER');
const contact = { name: 'BE fixture', phone: '+70000000000' };
const devices = [];
const sessionResults = [];

async function fixture({ guest = false, delivery = false, paymentMethod = 'online_card' } = {}) {
  const { data: cart } = await request('cart_create', '/carts', {
    method: 'POST', token, body: guest ? { restaurantId, guest, contact } : { restaurantId }, codes: [201],
  });
  const path = '/carts/' + cart.id;
  await request('cart_items', path + '/items', {
    method: 'PUT', token, body: { items: [{ menuItemId: item.id, quantity: 1 }] },
  });
  const body = delivery ? { type: 'delivery', address: { raw: 'BE fixture', location: { lat: 59.94, lon: 30.33 } } } :
    { type: 'pickup' };
  const { data: priced } = await request('cart_fulfillment', path + '/fulfillment', { method: 'PUT', token, body });
  const order = await request('order_create', '/orders', {
    method: 'POST', token, key: true, codes: [201],
    body: { cartId: cart.id, paymentMethod, expectedTotal: priced.total,
      ...(guest && { guestAccessKey: randomBytes(32).toString('base64url') }),
      ...(profile === 'pos' && { channel: 'staff_fax', contact }),
    },
  });
  return { path: '/orders/' + order.data.id, cookie: order.cookie, id: order.data.id };
}

async function runSession(guestOrder, guestDelivery) {
  if (profile === 'guest') {
    await request('guest_payment_methods', guestOrder.path + '/payment-methods', { cookie: guestOrder.cookie });
    await request('guest_delivery_status', guestDelivery.path + '/delivery', { cookie: guestDelivery.cookie });
    return {};
  }
  const pos = profile === 'pos';
  const order = await fixture({ delivery: profile === 'courier', paymentMethod: pos ? 'pos' : 'online_card' });
  // The payment service consumes an independent Kafka projection asynchronously.
  await sleep(1000);
  if (pos) {
    const started = Date.now();
    let payment;
    for (let attempt = 0; attempt < 10; attempt++) {
      const { status, data } = await request('pos_initiate', order.path + '/payments/pos', {
        method: 'POST', token, key: true, body: { tender: 'card' }, codes: [201, 404],
      });
      if (status === 201) {
        payment = data;
        break;
      }
      if (attempt === 9) throw new Error('POS order projection did not converge');
      await sleep(250);
    }
    await poll('pos_confirm', order.path + '/payments/' + payment.id, { token }, data => data.status === 'paid');
    return { confirmationMs: Date.now() - started };
  }
  await poll('payment_projection', order.path + '/payment-methods', { token }, () => true);
  const started = Date.now();
  await request('payment_create', order.path + '/payments', {
    method: 'POST', token, key: true, body: { method: 'online_card' }, codes: [201],
  });
  if (profile === 'courier') {
    await poll('courier_confirm', order.path + '/delivery', { token }, data => data.status === 'delivered');
  } else {
    await poll('order_ready', order.path, { token }, data => data.status === 'ready');
  }
  return { orderId: order.id, confirmationMs: Date.now() - started };
}

const guestOrder = profile === 'guest' ? await fixture({ guest: true }) : undefined;
const guestDelivery = profile === 'guest' ? await fixture({ guest: true, delivery: true }) : undefined;
if (guestOrder) {
  if (!guestOrder.cookie || !guestDelivery.cookie) throw new Error('Guest order has no access cookie');
  await poll('guest_projection', guestOrder.path + '/payment-methods', { cookie: guestOrder.cookie }, () => true);
  const auth = { cookie: guestDelivery.cookie };
  await poll('guest_delivery_projection', guestDelivery.path + '/payment-methods', auth, () => true);
  await request('guest_delivery_payment', guestDelivery.path + '/payments', {
    ...auth, method: 'POST', key: true, body: { method: 'online_card' }, codes: [201],
  });
  await poll('guest_delivery_fixture', guestDelivery.path + '/delivery', auth, data => data.status === 'delivered');
}
if (profile === 'push') {
  for (const platform of ['apns', 'fcm', 'huawei']) {
    const { data } = await request('device_register', '/notifications/device-tokens', {
      method: 'POST', token, body: { platform, token: 'be-integration-' + randomUUID() }, codes: [201],
    });
    devices.push(data.id);
  }
}

const started = Date.now();
const begin = performance.now();
const active = new Set();
for (let slot = 0; slot < count; slot++) {
  const delay = begin + slot * intervalMs - performance.now();
  if (delay > 0) await sleep(delay);
  const pending = runSession(guestOrder, guestDelivery).then(
    result => sessionResults.push({ slot, ok: true, ...result }),
    error => sessionResults.push({ slot, ok: false, error: error.message }),
  ).finally(() => active.delete(pending));
  active.add(pending);
}
await Promise.all(active);
const finished = Date.now();
if (devices.length) {
  await sleep(3000);
  for (const id of devices) await request('device_remove', '/notifications/device-tokens/' + id, {
    method: 'DELETE', token, codes: [204],
  });
}
await writeFile(output, JSON.stringify({ profile, started, finished, count, intervalMs, sessionResults, samples }) + '\n',
  { flag: 'wx' });
if (sessionResults.some(result => !result.ok)) process.exitCode = 1;
