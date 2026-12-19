#!/usr/bin/env python3
import json,pathlib,subprocess,sys,uuid
root=pathlib.Path(sys.argv[1])
rows=[json.loads(line) for line in (root/'orders.jsonl').read_text().splitlines()] if (root/'orders.jsonl').exists() else []
created={r['orderId']:r for r in rows}
attempts=[json.loads(line) for line in (root/'attempts.jsonl').read_text().splitlines()] if (root/'attempts.jsonl').exists() else []
def query(db, sql):
    out=subprocess.check_output(['docker','exec','food-platform-observe-postgres-1','psql','-X','-U','postgres','-d',db,'-Atc',sql],text=True)
    return json.loads(out)
def chunks(values,size=200):
    cleaned=list(dict.fromkeys(str(uuid.UUID(i)) for i in values))
    for i in range(0,len(cleaned),size):yield ','.join("'"+x+"'" for x in cleaned[i:i+size])
orders_by_id={}
for column,values in [('id',created),('cart_id',[a['cartId'] for a in attempts])]:
    for ids in chunks(values):
        rows=query('orders',f"SELECT coalesce(json_agg(t),'[]') FROM (SELECT id,cart_id,status,payment_status,total,currency,created_at,updated_at FROM orders WHERE {column} IN ({ids})) t")
        orders_by_id.update({r['id']:r for r in rows})
payments=[];history=[]
for ids in chunks(orders_by_id):
    payments.extend(query('payment',f"SELECT coalesce(json_agg(t),'[]') FROM (SELECT id,order_id,status,amount,currency,paid_at FROM payments WHERE order_id IN ({ids})) t"))
    history.extend(query('orders',f"SELECT coalesce(json_agg(t),'[]') FROM (SELECT order_id,seq,from_status,to_status,at FROM order_status_history WHERE order_id IN ({ids}) ORDER BY order_id,seq) t"))
(root/'db-reconciliation.json').write_text(json.dumps({'orders':list(orders_by_id.values()),'payments':payments,'history':history},indent=2))
