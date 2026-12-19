import { readFile, writeFile } from 'node:fs/promises';
import { randomUUID } from 'node:crypto';
import { setTimeout as sleep } from 'node:timers/promises';
import { join } from 'node:path';
const root=process.argv[2];
const db=JSON.parse(await readFile(join(root,'db-reconciliation.json')));
if(!db.orders) process.exit(0);
const attempts=await readFile(join(root,'attempts.jsonl'),'utf8').then(s=>s.trim().split('\n').map(JSON.parse)).catch(()=>[]);
const accepted=await readFile(join(root,'orders.jsonl'),'utf8').then(s=>s.trim().split('\n').map(JSON.parse)).catch(()=>[]);
const pAttempts=await readFile(join(root,'payment-attempts.jsonl'),'utf8').then(s=>s.trim().split('\n').map(JSON.parse)).catch(()=>[]);
const buyers=JSON.parse(await readFile(process.env.PERF_ACTORS_FILE,'utf8'));
const staff={phone:process.env.PERF_STAFF_PHONE,password:process.env.PERF_STAFF_PASSWORD};
const records=[];
async function call(path,{actor,method='GET',body,key,port=3080,codes=[200]}={}) {
  const headers={'X-Request-Id':randomUUID()}; if(actor?.token)headers.Authorization='Bearer '+actor.token;
  if(body)headers['Content-Type']='application/json';if(key)headers['Idempotency-Key']=key;
  const response=await fetch(`http://127.0.0.1:${port}/api${path}`,{method,headers,body:JSON.stringify(body),redirect:'error',signal:AbortSignal.timeout(10000)});
  const data=await response.json();if(!codes.includes(response.status))throw Error(`${response.status}:${data.code||'unexpected'}`);return data;
}
async function login(actor,port=3080) {actor.token=(await call('/auth/login',{method:'POST',body:{phone:actor.phone,password:actor.password},port})).accessToken;}
for(const buyer of buyers)await login(buyer);await login(staff,3081);
const begun=Date.now();
const remaining=db.orders.filter(o=>!['closed','cancelled'].includes(o.status));
async function recover(order) {
  const record={orderId:order.id,initial:order.status,start:Date.now()};
  try {
    const source=accepted.find(a=>a.orderId===order.id)||attempts.find(a=>a.cartId===order.cart_id);
    if(!source)throw Error('owner not established');
    const actor=buyers[source.buyer], orderPath='/orders/'+order.id;
    let current=await call(orderPath,{actor});
    const payment=db.payments.find(p=>p.order_id===order.id);
    if(current.status==='pending_payment'&&!payment) {
      const key=pAttempts.find(p=>p.orderId===order.id)?.key||randomUUID();
      await call(orderPath+'/payments',{actor,method:'POST',key,body:{method:'online_card'},codes:[201,202]});
    }
    const deadline=Date.now()+25000;
    while(Date.now()<deadline) {
      current=await call(orderPath,{actor});
      if(current.status==='ready'&&current.paymentStatus==='paid')current=await call(orderPath+'/issuance',{actor:staff,method:'POST',port:3081});
      if(['closed','cancelled','not_received'].includes(current.status))break;
      await sleep(1000);
    }
    record.final=current.status;record.payment=current.paymentStatus;
  }catch(e){record.error=e.message;}
  record.end=Date.now();records.push(record);
}
const workers=Array.from({length:4},async()=>{while(remaining.length && Date.now()-begun<120000){ const order=remaining.shift(); await recover(order); await sleep(500); }});
await Promise.all(workers);
await writeFile(join(root,'recovery.json'),JSON.stringify({begun,end:Date.now(),records},null,2));
