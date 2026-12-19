#!/usr/bin/env python3
import json,pathlib,sys,urllib.request
root=pathlib.Path(sys.argv[1]); db=json.loads((root/'db-reconciliation.json').read_text()); ids={r['id']:r for r in db['orders']}
snapshot=json.loads((root/'reconciliation.json').read_text())
if not (root/'recovery.json').exists() and len(snapshot)==len(ids) and all(all('reference' in p for p in r['psp']) for r in snapshot):
    ops=[p for r in snapshot for p in r['psp']]
else:
    http=urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with http.open('http://127.0.0.1:9191/_inspect/payments',timeout=10) as res: psp=json.load(res)
    ops=[{k:p[k] for k in ('id','reference','orderId','status','amount','currency','createdAt','finalAt') if k in p} for p in psp['operations'] if p['orderId'] in ids]
checks=[]
for oid,order in ids.items():
    p=[p for p in ops if p['orderId']==oid]; paid=[p for p in p if p['status']=='paid']; matching=[p for p in db['payments'] if p['order_id']==oid and p['status']=='paid']
    valid=(order['status']=='closed' and order['payment_status']=='paid' and len(p)==len(paid)==len(matching)==1 and paid[0]['amount']==matching[0]['amount']==order['total'] and paid[0]['currency']==matching[0]['currency']==order['currency'] and paid[0]['reference']==matching[0]['id'])
    checks.append({'orderId':oid,'status':order['status'],'valid':valid,'psp':p})
(root/'psp-final-reconciliation.json').write_text(json.dumps(checks,indent=2)); print('final PSP match',sum(c['valid'] for c in checks),'/',len(checks))
if not all(c['valid'] for c in checks):sys.exit(1)
