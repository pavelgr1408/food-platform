#!/usr/bin/env python3
import json,sys,pathlib,math,collections

def percentile(values,p):
    return sorted(values)[math.ceil(len(values)*p)-1] if values else None

def summarize(root):
    interval=json.loads((root/'interval.json').read_text()); start=interval['start']*1000; end=interval['offeredEnd']*1000
    rows=[json.loads(x) for x in (root/'requests.jsonl').read_text().splitlines() if x]
    rows=[r for r in rows if isinstance(r['ctx'],int)]
    measured=[r for r in rows if start<=r['start']<end]
    seconds=(end-start)/1000
    ops={}
    for op in sorted({r['operation'] for r in rows}):
        data=[r for r in rows if r['operation']==op]; latency=[r['end']-r['start'] for r in data]
        ops[op]={'count':len(data),'p50':percentile(latency,.5),'p90':percentile(latency,.9),'p95':percentile(latency,.95),'p99':percentile(latency,.99),'max':max(latency),'mean':sum(latency)/len(latency),'errors':sum(r['result']!='ok' for r in data)}
    latency=[r['end']-r['start'] for r in rows]; errors=sum(r['result']!='ok' for r in rows)
    config=json.loads((root/'configuration.json').read_text()); planned=interval['planned']; success=interval['success']; targets={'order_create':(1000,2000),'payment_create':(2000,5000)}
    checks={op:val['p95']<=targets.get(op,(500,1000))[0] and val['p99']<=targets.get(op,(500,1000))[1] for op,val in ops.items()}
    recon=json.loads((root/'reconciliation.json').read_text()); paid=[r['paid']-r['start'] for r in recon if r.get('paid')]; paid_p95=percentile(paid,.95); paid_p99=percentile(paid,.99)
    db=json.loads((root/'db-reconciliation.json').read_text()) if (root/'db-reconciliation.json').exists() else {}
    known={r['orderId']:r for r in recon}; db_orders=db.get('orders',[]) if isinstance(db,dict) else []; db_payments=db.get('payments',[]) if isinstance(db,dict) else []; db_history=db.get('history',[]) if isinstance(db,dict) else []
    legal={('', 'pending_payment'),('pending_payment','accepted'),('pending_payment','cancelled'),('accepted','cooking'),('accepted','cancelled'),('cooking','ready'),('ready','handed_over'),('ready','not_received'),('ready','on_delivery'),('on_delivery','delivered'),('on_delivery','not_received'),('delivered','closed'),('handed_over','closed'),('not_received','closed')}
    db_issues=[]
    for order in db_orders:
        oid=order['id']; expected=known.get(oid); paid_rows=[p for p in db_payments if p['order_id']==oid and p['status']=='paid']; transitions=[h for h in db_history if h['order_id']==oid]
        if not expected or order['status']!='closed' or order['payment_status']!='paid' or len(paid_rows)!=1 or paid_rows[0]['amount']!=order['total'] or paid_rows[0]['currency']!=order['currency'] or any((h['from_status'],h['to_status']) not in legal for h in transitions): db_issues.append(oid)
    if len(db_orders)!=len(known): db_issues.append('order count mismatch')
    passed=not db_issues and not interval['stop'] and success/planned>=.995 and interval['dropped']/planned<=.001 and errors/max(1,len(rows))<=.005 and interval['orders']==interval['matched'] and all(checks.values()) and (not paid or paid_p95<=5000 and paid_p99<=10000)
    result={'config':config,'interval':interval,'rps':len(measured)/seconds,'iteration_rate':interval['started']/seconds,'orders_per_second':interval['closed']/seconds,'p50':percentile(latency,.5),'p90':percentile(latency,.9),'p95':percentile(latency,.95),'p99':percentile(latency,.99),'max':max(latency) if latency else None,'mean':sum(latency)/len(latency) if latency else None,'errors':errors,'error_rate':errors/max(1,len(rows)),'http_codes':dict(collections.Counter(r['status'] for r in rows)),'requests':len(rows),'operations':ops,'payment_e2e_p95':paid_p95,'payment_e2e_p99':paid_p99,'slo_http_checks':checks,'slo_provisional':passed,'db_issues':db_issues,'db_order_count':len(db_orders),'db_payment_count':len(db_payments)}
    (root/'summary.json').write_text(json.dumps(result,indent=2)); return result
if __name__=='__main__':
    r=summarize(pathlib.Path(sys.argv[1])); print(json.dumps({k:r[k] for k in ['rps','iteration_rate','orders_per_second','p95','p99','error_rate','slo_provisional']}))
