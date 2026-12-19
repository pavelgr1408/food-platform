import { randomUUID, randomInt } from 'node:crypto';
import { mkdir, writeFile, appendFile, readFile, access } from 'node:fs/promises';
import { setTimeout as sleep } from 'node:timers/promises';
import { join } from 'node:path';

const [output, profile = 'mixed', rateArg = '1', secondsArg = '120', model = 'open'] = process.argv.slice(2);
const rate = Number(rateArg), seconds = Number(secondsArg);
const weights = { mixed: [55,15,20], read: [85,5,5], write: [20,60,10], smoke: [25,50,15] }[profile];
if (!output || !weights || !Number.isInteger(rate) || rate < 1 || rate > 80 || !Number.isInteger(seconds) || seconds < 1 || !['open','closed'].includes(model)) throw Error('usage: load.mjs OUTPUT mixed|read|write|smoke RATE SECONDS open|closed');
await mkdir(output, {recursive:false});
const restaurantId = 'a1000000-0000-4000-8000-000000000004';
const run = randomUUID();
const requests = [], sessions = [], orders = [], buyers = [];
let active = 0, peak = 0, dropped = 0, stop = '', running = true;
const staff = { phone: process.env.PERF_STAFF_PHONE, password: process.env.PERF_STAFF_PASSWORD };
const syntheticPassword = randomUUID();
const actorFile = process.env.PERF_ACTORS_FILE;
if (!actorFile || !staff.phone || !staff.password) throw Error('PERF_ACTORS_FILE, PERF_STAFF_PHONE and PERF_STAFF_PASSWORD required');
function check(condition, message) { if (!condition) throw Error(message); }
async function request(ctx, operation, path, { method='GET', body, actor, key, codes=[200], port=3080 }={}) {
  const start = Date.now(), id = randomUUID();
  let status = 0, result = 'transport';
  try {
    const headers = {'X-Request-Id':id};
    if (actor?.accessToken) headers.Authorization = `Bearer ${actor.accessToken}`;
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    if (key) headers['Idempotency-Key'] = key;
    const res = await fetch(`http://127.0.0.1:${port}/api${path}`, {method,headers,body:JSON.stringify(body),redirect:'error',signal:AbortSignal.timeout(10000)});
    status = res.status;
    const data = await res.json();
    result = codes.includes(status) ? 'ok' : String(data.code ?? status);
    check(result === 'ok', `${operation}:${result}`);
    return {data,status,replay:res.headers.get('Idempotent-Replay')};
  } catch (e) {
    if (!status) result = e.name === 'TimeoutError' ? 'timeout' : 'transport';
    throw Error(`${operation}:${result}`);
  } finally {
    const record = { ctx,operation,method,port,id,start,end:Date.now(),status,result };
    requests.push(record); await appendFile(join(output,'requests.jsonl'),JSON.stringify(record)+'\n');
  }
}
async function login(actor, port=3080) { Object.assign(actor,(await request('setup','login','/auth/login',{method:'POST',body:{phone:actor.phone,password:actor.password},port})).data); }
async function refresh(actor,port=3080) { Object.assign(actor,(await request('refresh','refresh','/auth/refresh',{method:'POST',body:{refreshToken:actor.refreshToken},port})).data); }
try { buyers.push(...JSON.parse(await readFile(actorFile,'utf8'))); }
catch (e) {
  if (e.code !== 'ENOENT') throw e;
  for (let i=0;i<4;i++) {
    const buyer = {phone:'+120255501'+String(randomInt(0,100)).padStart(2,'0'),password:syntheticPassword};
    await request('setup','register','/auth/register',{method:'POST',body:buyer,codes:[201]}); buyers.push(buyer);
    await writeFile(actorFile,JSON.stringify(buyers),{mode:0o600});
  }
}
for (const buyer of buyers) await login(buyer);
await login(staff,3081);
const menuPath = `/restaurants/${restaurantId}/menu`;
const menu = (await request('setup','menu',menuPath)).data;
const items = menu.categories.flatMap(c=>c.items).filter(i=>i.available && !i.modifiers?.length);
check(items.length > 0,'no available items');
const queuePath = `/orders/queue?restaurantId=${restaurantId}&limit=20&sort=newest`;
async function checkout(ctx, actor, duplicate=false) {
  const start=Date.now();
  const item=items[ctx%items.length];
  const cart=(await request(ctx,'cart_create','/carts',{method:'POST',actor,body:{restaurantId},codes:[201]})).data;
  const path=`/carts/${cart.id}`;
  await request(ctx,'cart_items',path+'/items',{method:'PUT',actor,body:{items:[{menuItemId:item.id,quantity:1}]}});
  const priced=(await request(ctx,'cart_fulfillment',path+'/fulfillment',{method:'PUT',actor,body:{type:'pickup'}})).data;
  const key=randomUUID(), body={cartId:cart.id,paymentMethod:'online_card',expectedTotal:priced.total};
  await appendFile(join(output,'attempts.jsonl'),JSON.stringify({ctx,cartId:cart.id,buyer:buyers.indexOf(actor),key,amount:priced.total.amount,currency:priced.total.currency})+'\n');
  const order=(await request(ctx,'order_create','/orders',{method:'POST',actor,body,key,codes:[201]})).data;
  const rec={ctx,orderId:order.id,number:order.number,amount:order.total.amount,currency:order.total.currency,start,created:Date.now(),buyer:buyers.indexOf(actor)};
  orders.push(rec); await appendFile(join(output,'orders.jsonl'),JSON.stringify({...rec,event:'created'})+'\n');
  check(order.total.amount===priced.total.amount && order.total.currency===priced.total.currency,'total mismatch');
  if (duplicate) {
    const replay=await request(ctx,'order_replay','/orders',{method:'POST',actor,body,key,codes:[201]});
    check(replay.data.id===order.id && replay.replay==='true','order replay mismatch');
  }
  const orderPath=`/orders/${order.id}`, payKey=randomUUID(), payBody={method:'online_card'};
  await appendFile(join(output,'payment-attempts.jsonl'),JSON.stringify({ctx,orderId:order.id,key:payKey,buyer:buyers.indexOf(actor)})+'\n');
  const payment=(await request(ctx,'payment_create',orderPath+'/payments',{method:'POST',actor,body:payBody,key:payKey,codes:[201,202]})).data;
  rec.paymentId=payment.id;
  await appendFile(join(output,'orders.jsonl'),JSON.stringify({...rec,event:'payment_created'})+'\n');
  if (duplicate) {
    const replay=await request(ctx,'payment_replay',orderPath+'/payments',{method:'POST',actor,body:payBody,key:payKey,codes:[201,202]});
    check(replay.data.id===payment.id && replay.replay==='true','payment replay mismatch');
  }
  const deadline=Date.now()+25000;
  while(Date.now()<deadline) {
    await sleep(1000);
    const current=(await request(ctx,'order_status',orderPath,{actor})).data;
    if (current.paymentStatus==='paid' && !rec.paid) rec.paid=Date.now();
    if (current.status==='ready') {
      const p=(await request(ctx,'payment_status',orderPath+'/payments/'+payment.id,{actor})).data;
      check(p.status==='paid' && p.amount.amount===rec.amount && p.amount.currency===rec.currency,'payment mismatch');
      const closed=(await request(ctx,'staff_issue',orderPath+'/issuance',{method:'POST',actor:staff,port:3081})).data;
      check(closed.status==='closed' && closed.paymentStatus==='paid','issuance mismatch');
      rec.closed=Date.now(); await appendFile(join(output,'orders.jsonl'),JSON.stringify({...rec,event:'closed'})+'\n'); return;
    }
    check(!['cancelled','not_received'].includes(current.status),'unexpected order terminal status');
  }
  throw Error('order convergence timeout');
}
async function iteration(ctx, scenario) {
  const start=Date.now(); active++; peak=Math.max(peak,active);
  let result='ok';
  try {
    const actor=buyers[ctx%buyers.length];
    if (scenario==='read') {
      await request(ctx,'restaurants','/restaurants?address='+encodeURIComponent('Санкт-Петербург'));
      const data=(await request(ctx,'menu',menuPath)).data; check(data.categories.length>0,'empty menu');
    } else if (scenario==='write') await checkout(ctx,actor,profile==='smoke'||ctx%20===0);
    else if (scenario==='status') {
      const owned=orders.filter(o=>o.buyer===ctx%buyers.length && o.closed);
      if (owned.length) await request(ctx,'order_status',`/orders/${owned[ctx%owned.length].orderId}`,{actor});
      else await request(ctx,'order_list','/orders',{actor});
    } else await request(ctx,'staff_queue',queuePath,{actor:staff,port:3081});
  } catch(e) { result=e.message; }
  finally { active--; const row={ctx,scenario,start,end:Date.now(),result}; sessions.push(row); await appendFile(join(output,'sessions.jsonl'),JSON.stringify(row)+'\n'); }
}
function scenario(i) { const n=(i*37)%100; return n<weights[0]?'read':n<weights[0]+weights[1]?'write':n<weights.reduce((a,b)=>a+b)?'status':'staff'; }
await writeFile(join(output,'configuration.json'),JSON.stringify({run,profile,rate,seconds,model,weights,restaurantId,items:items.map(i=>i.id)}));
const start=Date.now(), pending=new Set();
let id=0, lastBad=0, lastBusinessBad=0, lastSlow=0, nextRefresh=start+600000;
async function monitor() {
  while(running) {
    await sleep(3000); if (!running) break;
    const now=Date.now();
    const past=requests.filter(r=>r.end>now-30000 && r.end<=now);
    if(past.length>=10) { const latencies=past.map(r=>r.end-r.start).sort((a,b)=>a-b); if(latencies[Math.ceil(latencies.length*.99)-1]>10000){ if(!lastSlow)lastSlow=now; else if(now-lastSlow>=30000)stop='p99 exceeds 10 seconds'; } else lastSlow=0; }
    try { await access(join(output,'STOP')); stop='external safety stop'; } catch {}
    const fail=past.filter(r=>r.result!=='ok').length;
    const finished=sessions.filter(r=>r.end>now-30000&&r.end<=now);
    if(finished.length>=10&&finished.filter(r=>r.result!=='ok').length/finished.length>0.1) { if(!lastBusinessBad)lastBusinessBad=now; else if(now-lastBusinessBad>=30000)stop='business failures >10% in consecutive windows'; } else lastBusinessBad=0;
    if(past.length>=10 && fail/past.length>0.1) { if(!lastBad) lastBad=now; else if(now-lastBad>=30000) stop='technical errors >10% in consecutive windows'; } else lastBad=0;
    try {
      const res=await fetch('http://127.0.0.1:9190/api/v1/query?query=up',{signal:AbortSignal.timeout(3000),redirect:'error'});
      const d=await res.json();
      let allowedFault;
      if(process.env.PERF_FAULT_COMPONENT) {
        const fault=await readFile(join(output,'fault.json'),'utf8').then(JSON.parse).catch(()=>null);
        if(fault && (!fault.end || now/1000-fault.end<30)) allowedFault=process.env.PERF_FAULT_COMPONENT;
      }
      if(!d.data.result.length || d.data.result.some(r=>r.value[1]!=='1' && r.metric.component!==allowedFault)) stop='scrape target unavailable';
      if (now>=nextRefresh) { for(const b of buyers) await refresh(b); await refresh(staff,3081); nextRefresh=now+600000; }
    } catch {stop='monitoring/refresh unavailable';}
    await appendFile(join(output,'generator.jsonl'),JSON.stringify({time:now,active,dropped,heap:process.memoryUsage(),cpu:process.cpuUsage(),started:id,completed:sessions.length,stop})+'\n');
  }
}
const watcher=monitor();
if(model==='open') {
  for(let slot=0;slot<rate*seconds && !stop;slot++) {
    const target=start+slot*1000/rate; await sleep(Math.max(0,target-Date.now()));
    if(stop) break;
    if(Date.now()-target>1000 || pending.size>=128){dropped++;continue;}
    const ctx=id++; const p=iteration(ctx,scenario(slot)).finally(()=>pending.delete(p)); pending.add(p);
  }
} else {
  for(let worker=0;worker<rate;worker++) pending.add((async()=>{while(Date.now()<start+seconds*1000&&!stop){const ctx=id++; await iteration(ctx,scenario(ctx)); await sleep(1000);}})());
}
const offeredEnd=Math.min(Date.now(),start+seconds*1000); await Promise.all(pending); running=false; await watcher;
const end=Date.now();
const psp=await (await fetch('http://127.0.0.1:9191/_inspect/payments',{redirect:'error',signal:AbortSignal.timeout(10000)})).json();
const reconcile=orders.map(o=>{const matches=psp.operations.filter(p=>p.orderId===o.orderId);return {...o,psp:matches.map(({id,reference,orderId,status,amount,currency,createdAt,finalAt})=>({id,reference,orderId,status,amount,currency,createdAt,finalAt})),valid:o.closed&&matches.length===1&&matches[0].status==='paid'&&matches[0].amount===o.amount&&matches[0].currency===o.currency};});
await writeFile(join(output,'reconciliation.json'),JSON.stringify(reconcile,null,2));
await writeFile(join(output,'interval.json'),JSON.stringify({start:start/1000,end:end/1000,offeredEnd:offeredEnd/1000,planned:model==='open'?rate*seconds:id,started:id,completed:sessions.length,dropped,peak,stop,success:sessions.filter(s=>s.result==='ok').length,orders:orders.length,closed:orders.filter(o=>o.closed).length,matched:reconcile.filter(o=>o.valid).length}));
console.log(JSON.stringify({started:id,dropped,peak,stop,failed:sessions.filter(s=>s.result!=='ok').length,orders:orders.length,closed:orders.filter(o=>o.closed).length,matched:reconcile.filter(o=>o.valid).length}));
