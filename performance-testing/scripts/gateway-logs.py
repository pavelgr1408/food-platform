#!/usr/bin/env python3
import datetime,json,pathlib,subprocess,sys
root=pathlib.Path(sys.argv[1]); interval=json.loads((root/'interval.json').read_text())
ids={json.loads(line)['id'] for line in (root/'requests.jsonl').read_text().splitlines()}
start=datetime.datetime.fromtimestamp(interval['start'],datetime.timezone.utc).isoformat(); end=datetime.datetime.fromtimestamp(interval['end'],datetime.timezone.utc).isoformat()
process=subprocess.Popen(['docker','logs','--since',start,'--until',end,'food-platform-observe-gateway-1'],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True)
count=0
with (root/'gateway-correlated.jsonl').open('w') as f:
    for line in process.stdout:
        try: d=json.loads(line)
        except json.JSONDecodeError:continue
        if d.get('request_id') not in ids:continue
        selected={k:d[k] for k in ('request_id','method','status','duration','upstream_status') if k in d};f.write(json.dumps(selected)+'\n');count+=1
if process.wait()!=0:raise SystemExit('docker logs failed')
print('correlated gateway rows',count)
