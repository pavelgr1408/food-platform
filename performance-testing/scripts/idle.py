#!/usr/bin/env python3
import json, pathlib, subprocess, sys, time, urllib.request

root = pathlib.Path(sys.argv[1]); root.mkdir(parents=True, exist_ok=False)
started = time.time()
with (root / 'docker-stats.jsonl').open('w') as stream:
    while time.time() - started < 300:
        names = subprocess.check_output(['docker','ps','--filter','label=com.docker.compose.project=food-platform-observe','--format','{{.Names}}'], text=True).splitlines()
        lines = subprocess.check_output(['docker','stats','--no-stream','--format','{{json .}}', *names], text=True).splitlines()
        stream.write(json.dumps({'timestamp':time.time(),'containers':[json.loads(line) for line in lines]})+'\n'); stream.flush()
        time.sleep(10)
ended = time.time()
(root/'interval.json').write_text(json.dumps({'start':started,'end':ended}))
