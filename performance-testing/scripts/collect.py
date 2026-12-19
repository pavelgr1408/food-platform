#!/usr/bin/env python3
import concurrent.futures, json, pathlib, sys, urllib.parse, urllib.request

root = pathlib.Path(sys.argv[1])
interval = json.loads((root/'interval.json').read_text())
folder='prometheus'
if len(sys.argv)>2 and sys.argv[2]=='--recovery':
    recovery=json.loads((root/'recovery.json').read_text()); interval={'start':interval['offeredEnd'],'end':recovery['end']/1000}; folder='prometheus-recovery'
registry = json.loads((pathlib.Path(__file__).parent.parent/'observability/queries.json').read_text())
http = urllib.request.build_opener(urllib.request.ProxyHandler({}))

def query(item):
    name, expr = item
    params = urllib.parse.urlencode(dict(query=expr, start=interval['start'], end=interval['end'], step='5s'))
    with http.open('http://127.0.0.1:9190/api/v1/query_range?'+params,timeout=60) as response:
        data=json.load(response)
    (root/folder/f'{name}.json').write_text(json.dumps(data))
    return name,len(data.get('data',{}).get('result',[]))

(root/folder).mkdir(exist_ok=True)
with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
    for result in pool.map(query,registry.items()): print(*result)
