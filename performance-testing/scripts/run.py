#!/usr/bin/env python3
import argparse, datetime, json, os, pathlib, shutil, subprocess, sys, time

base=pathlib.Path(__file__).resolve().parent
parser=argparse.ArgumentParser()
parser.add_argument('name'); parser.add_argument('profile'); parser.add_argument('rate',type=int); parser.add_argument('seconds',type=int); parser.add_argument('--model',default='open'); parser.add_argument('--fault',choices=['mock-externals','menu','notification']); parser.add_argument('--fault-seconds',type=int,default=30)
a=parser.parse_args()
assert 30<=a.fault_seconds<=60
if subprocess.check_output(['docker','context','show'],text=True).strip()!='desktop-linux': raise SystemExit('unexpected Docker context')
root=base.parent/'results'/(a.name+'-'+datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ'))
containers=subprocess.check_output(['docker','ps','--filter','label=com.docker.compose.project=food-platform-observe','--format','{{.Names}}'],text=True).splitlines()
if len(containers)!=22: raise SystemExit(f'expected 22 containers, found {len(containers)}')
def inventory():
    result={}
    for db,table in [('orders','orders'),('payment','payments'),('auth','users'),('menu','items')]:
        result[db]=int(subprocess.check_output(['docker','exec','food-platform-observe-postgres-1','psql','-X','-U','postgres','-d',db,'-Atc',f'SELECT count(*) FROM {table}'],text=True))
    return result
before=inventory()
env=os.environ.copy(); env['NO_PROXY']=env['no_proxy']='127.0.0.1,localhost'
if a.fault: env['PERF_FAULT_COMPONENT']=a.fault
process=subprocess.Popen(['node',str(base/'load.mjs'),str(root),a.profile,str(a.rate),str(a.seconds),a.model],env=env)
for _ in range(50):
    if root.exists(): break
    if process.poll() is not None: raise SystemExit(process.returncode)
    time.sleep(.1)
(root/'dataset-before.json').write_text(json.dumps(before))
paused=None; fault_done=False; phase_start=time.time(); pause_at=None
try:
    with (root/'docker-stats.jsonl').open('w') as stream:
        while process.poll() is None:
            now=time.time()
            if a.fault and not fault_done and now-phase_start>=310 and not paused:
                paused='food-platform-observe-'+a.fault+'-1'
                subprocess.run(['docker','pause',paused],check=True); pause_at=time.time()
                (root/'fault.json').write_text(json.dumps({'component':a.fault,'start':pause_at}))
            if paused and now-pause_at>=a.fault_seconds:
                subprocess.run(['docker','unpause',paused],check=True); paused=None; fault_done=True
                (root/'fault.json').write_text(json.dumps({'component':a.fault,'start':pause_at,'end':time.time()}))
            lines=subprocess.check_output(['docker','stats','--no-stream','--format','{{json .}}',*containers],text=True).splitlines()
            stats=[json.loads(line) for line in lines]
            stream.write(json.dumps({'timestamp':time.time(),'containers':stats})+'\n'); stream.flush()
            if any(float(s['MemPerc'].rstrip('%'))>=95 for s in stats) or shutil.disk_usage(root).free<10*1024**3:
                (root/'STOP').write_text('resource safety threshold');
            states=subprocess.check_output(['docker','inspect','--format','{{.Name}} {{.State.OOMKilled}} {{.RestartCount}} {{.State.Status}}',*containers],text=True).splitlines()
            if any(line.split()[1]!='false' or line.split()[2]!='0' or line.split()[3] not in ('running','paused') for line in states):
                (root/'STOP').write_text('container stopped, restarted or OOM killed')
            time.sleep(3 if paused else 10)
finally:
    if paused:
        subprocess.run(['docker','unpause',paused],check=True)
        (root/'fault.json').write_text(json.dumps({'component':a.fault,'start':pause_at,'end':time.time(),'early_restore':True}))
    if process.poll() is None:
        (root/'STOP').write_text('runner interrupted'); process.wait(timeout=60)
if process.returncode: raise SystemExit(process.returncode)
(root/'dataset-after.json').write_text(json.dumps(inventory()))
subprocess.run([sys.executable,str(base/'collect.py'),str(root)],check=True)
subprocess.run([sys.executable,str(base/'reconcile.py'),str(root)],check=True)
subprocess.run([sys.executable,str(base/'summary.py'),str(root)],check=True)
subprocess.run([sys.executable,str(base/'timeline.py'),str(root)],check=True)
subprocess.run([sys.executable,str(base/'gateway-logs.py'),str(root)],check=True)
db=json.loads((root/'db-reconciliation.json').read_text())
if isinstance(db,dict):
    for order in db['orders']:
        paid=[p for p in db['payments'] if p['order_id']==order['id'] and p['status']=='paid']
        if len(paid)>1 or any(p['amount']!=order['total'] or p['currency']!=order['currency'] for p in paid):
            raise SystemExit('financial integrity violation: stop all experiments')
    if any(o['status']!='closed' for o in db['orders']):
        (root/'db-reconciliation-initial.json').write_text(json.dumps(db,indent=2))
        subprocess.run(['node',str(base/'recover.mjs'),str(root)],env=env,check=True)
        subprocess.run([sys.executable,str(base/'reconcile.py'),str(root)],check=True)
        subprocess.run([sys.executable,str(base/'collect.py'),str(root),'--recovery'],check=True)
        final=json.loads((root/'db-reconciliation.json').read_text())
        if any(o['status'] not in ('closed','cancelled') for o in final['orders']):
            raise SystemExit('unresolved orders after recovery; diagnose before next stage')
    subprocess.run([sys.executable,str(base/'psp-check.py'),str(root)],check=True)
print(root,flush=True)
