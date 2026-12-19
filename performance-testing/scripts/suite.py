#!/usr/bin/env python3
"""Sequential adaptive capacity and reliability protocol for the existing stand."""
import json, math, os, pathlib, subprocess, sys, time
root=pathlib.Path(__file__).resolve().parent.parent

def latest(name):
    paths=sorted((root/'results').glob(name+'-*/summary.json'))
    return json.loads(paths[-1].read_text()) if paths else None

def run(name,profile,rate,seconds,model='open',fault=None):
    print(f'{name}: {profile} {rate} {seconds}s {model}',flush=True)
    cmd=[sys.executable,'-B',str(root/'scripts/run.py'),name,profile,str(rate),str(seconds),'--model',model]
    if fault: cmd.extend(['--fault',fault])
    subprocess.run(cmd,check=True)
    subprocess.run([sys.executable,'-B',str(root/'scripts/report.py')],check=True)
    return latest(name)

def passed(summary): return summary and summary['slo_provisional']

def severe(summary):
    reason=summary['interval']['stop']; return bool(reason) and reason not in ('technical errors >10% in consecutive windows','p99 exceeds 10 seconds','business failures >10% in consecutive windows')

baseline=latest('baseline2')
if not passed(baseline): raise SystemExit('baseline2 not successful; diagnose before capacity')
resume=os.environ.get('PERF_RESUME_BRACKET')
low,high=map(int,resume.split(',')) if resume else (2,None)
for rate in (() if resume else (5,10,20,40,80)):
    warm=run(f'transition-{rate}','mixed',rate,60)
    if severe(warm): raise SystemExit('safety stop: '+warm['interval']['stop'])
    if warm['interval']['stop'] or not passed(warm):
        high=rate; break
    result=run(f'ramp-{rate}','mixed',rate,300)
    if severe(result): raise SystemExit('safety stop: '+result['interval']['stop'])
    if passed(result): low=rate
    else: high=rate; break
print('capacity bracket',low,high,flush=True)
if high:
    # Refine from last successful point, a bounded upward increment.
    candidates=[]
    while low+1<high:
        rate=min(high-1,max(low+1,math.ceil(low*1.15)))
        if rate in candidates: break
        candidates.append(rate)
        result=run(f'refine-{rate}','mixed',rate,600)
        if severe(result): raise SystemExit('safety stop: '+result['interval']['stop'])
        if passed(result): low=rate
        else: high=rate
        if len(candidates)>=4:break
    stress=run('stress','mixed',min(80,max(low+1,math.ceil(low*1.15))),180)
    if severe(stress): raise SystemExit('safety stop: '+stress['interval']['stop'])
else:
    print('capacity upper bound not yet reached; generator maximum 80/s',flush=True)
(root/'capacity-bracket.json').write_text(json.dumps({'last_success':low,'first_failure':high}))
# Run reliability at confirmed sub-capacity. The spike is followed by separate recovery phases.
normal=max(1,math.floor(low*.55)); spike=min(80,max(normal+1,math.ceil(low*1.2)))
for i in range(1,3):
    for name,rate,seconds in [(f'spike-baseline-{i}',normal,300),(f'spike-{i}',spike,45),(f'spike-recovery-{i}',normal,300)]:
        s=run(name,'mixed',rate,seconds)
        if severe(s): raise SystemExit('safety stop: '+s['interval']['stop'])
for profile in ('read','write'):
    s=run(f'profile-{profile}',profile,normal,300)
    if severe(s): raise SystemExit('safety stop: '+s['interval']['stop'])
for clients in (1,5,10,20,40):
    s=run(f'closed-{clients}','mixed',clients,300,model='closed')
    if severe(s):raise SystemExit('safety stop: '+s['interval']['stop'])
    if not passed(s):break
# The long test uses 60% of measured safe capacity, rounded down.
s=run('soak','mixed',max(1,math.floor(low*.6)),3600)
if severe(s):raise SystemExit('safety stop: '+s['interval']['stop'])
# Approved faults are independent; only after the stable phase in each run.
for service in ('mock-externals','menu','notification'):
    s=run('resilience-'+service,'mixed',normal,960,fault=service)
    if severe(s):raise SystemExit('safety stop: '+s['interval']['stop'])
s=run('correctness','smoke',normal,300)
if severe(s):raise SystemExit('safety stop: '+s['interval']['stop'])
for i in range(1,3):
    for name,rate in [('baseline',1),('capacity',low),('failure',high)]:
        if rate is None:continue
        s=run(f'repeat-{name}-{i}','mixed',rate,300)
        if severe(s):raise SystemExit('safety stop: '+s['interval']['stop'])
print('suite complete',flush=True)
