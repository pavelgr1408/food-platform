#!/usr/bin/env python3
import csv, html, json, math, pathlib, sys
root=pathlib.Path(sys.argv[1]); interval=json.loads((root/'interval.json').read_text()); start=interval['start']; end=interval['end']
step=30
config=json.loads((root/'configuration.json').read_text())
req=[json.loads(line) for line in (root/'requests.jsonl').read_text().splitlines()]; req=[r for r in req if isinstance(r['ctx'],int)]
sessions=[json.loads(line) for line in (root/'sessions.jsonl').read_text().splitlines()]
orders=json.loads((root/'reconciliation.json').read_text())
gen=[json.loads(line) for line in (root/'generator.jsonl').read_text().splitlines()]
stat=[json.loads(line) for line in (root/'docker-stats.jsonl').read_text().splitlines()] if (root/'docker-stats.jsonl').exists() else []

def pct(values,p):return sorted(values)[math.ceil(len(values)*p)-1] if values else None

def prom_peak(metric,a,b):
    p=root/'prometheus'/f'{metric}.json'
    if not p.exists():return None
    vals=[float(v) for row in json.loads(p.read_text())['data']['result'] for t,v in row['values'] if a<=t<b and math.isfinite(float(v))];return max(vals,default=None)

rows=[]
for i in range(math.ceil((end-start)/step)):
    a=start+i*step;b=min(a+step,end); duration=b-a
    requests=[r for r in req if a<=r['start']/1000<b]; latency=[r['end']-r['start'] for r in requests]; finished=[r for r in sessions if a<=r['end']/1000<b]
    selected_stats=[r for r in stat if a<=r['timestamp']<b]; samples=[r for r in gen if a<=r['time']/1000<b]
    row={'elapsed_s':i*step,'start_utc_epoch':a,'window_s':duration,'target_iterations_s':config['rate'] if a<interval['offeredEnd'] and config['model']=='open' else 0,'started_s':sum(a<=r['start']/1000<b for r in sessions)/duration,'completed_s':len(finished)/duration,'http_rps':len(requests)/duration,'closed_s':sum(a<=(r.get('closed') or 0)/1000<b for r in orders)/duration,'p50_ms':pct(latency,.5),'p95_ms':pct(latency,.95),'p99_ms':pct(latency,.99),'errors_pct':100*sum(r['result']!='ok' for r in requests)/max(len(requests),1),'active_peak':max((r['active'] for r in samples),default=None),'generator_rss_bytes':max((r['heap']['rss'] for r in samples),default=None),'kafka_lag':prom_peak('kafka_lag',a,b),'outbox':prom_peak('outbox',a,b),'db_wait_seconds_s':prom_peak('db_wait',a,b)}
    for component in selected_stats[0]['containers'] if selected_stats else []:
        name=component['Name'].removeprefix('food-platform-observe-').removesuffix('-1')
        rows_for_component=[c for r in selected_stats for c in r['containers'] if c['Name']==component['Name']]
        row[name+'_cpu_pct']=max(float(c['CPUPerc'].rstrip('%')) for c in rows_for_component)
        row[name+'_mem_pct']=max(float(c['MemPerc'].rstrip('%')) for c in rows_for_component)
    rows.append(row)
fields=list(dict.fromkeys(k for row in rows for k in row))
with (root/'timeline.csv').open('w',newline='') as f:w=csv.DictWriter(f,fieldnames=fields);w.writeheader();w.writerows(rows)
# Raw 30-second measurements, individual points and phase/injection marks.
colors=['#2563eb','#c2410c','#0f766e','#7c3aed','#dc2626']
fault=json.loads((root/'fault.json').read_text()) if (root/'fault.json').exists() else {}
for title,unit,keys,threshold in [('intensity','ops/s',['target_iterations_s','started_s','http_rps','closed_s'],None),('latency','ms',['p50_ms','p95_ms','p99_ms'],1000),('errors','%',['errors_pct'],.5),('backlog','records',['kafka_lag','outbox'],None),('runtime','%',['kafka_mem_pct','postgres_mem_pct','orders_mem_pct','payment_mem_pct'],95)]:
    width,height=1000,360;left,top=75,65; w,h=900,230; maximum=max([1,threshold or 0]+[r[k] for r in rows for k in keys if r.get(k) is not None])*1.1
    x=lambda s:left+w*s/max(end-start,1);y=lambda v:top+h*(1-v/maximum)
    svg=[f'<svg xmlns="http://www.w3.org/2000/svg" width="{width}" height="{height}"><rect width="100%" height="100%" fill="white"/><text x="{left}" y="26" font-size="18" font-family="Arial">{html.escape(root.name)} · {title} ({unit})</text><text x="{left}" y="46" font-size="12" font-family="Arial">30 s windows · UTC epoch in timeline.csv · local Compose</text>']
    for j in range(5):
        v=maximum*j/4; yy=y(v); svg.append(f'<path d="M{left} {yy} H{left+w}" stroke="#ddd"/><text x="{left-8}" y="{yy+3}" text-anchor="end" font-size="11">{v:.1f}</text>')
    if fault.get('start'):
        fx=x(fault['start']-start); fw=x(fault.get('end',end)-start)-fx; svg.append(f'<rect x="{fx}" y="{top}" width="{max(0,fw)}" height="{h}" fill="#fecaca" opacity=".55"/>')
    if threshold is not None:svg.append(f'<path d="M{left} {y(threshold)} H{left+w}" stroke="#d22" stroke-dasharray="5 5"/>')
    for j,k in enumerate(keys):
        points=[(x(r['elapsed_s']),y(r[k])) for r in rows if r.get(k) is not None];col=colors[j]
        if points:svg.append(f'<polyline points="{" ".join(f"{a},{b}" for a,b in points)}" stroke="{col}" stroke-width="2" fill="none"/>')
        for a,b in points:svg.append(f'<circle cx="{a}" cy="{b}" r="2" fill="{col}"/>')
        svg.append(f'<text x="{left+j*225}" y="{height-10}" fill="{col}" font-size="11" font-family="Arial">{k}</text>')
    for i in range(5):
        v=(end-start)*i/4;svg.append(f'<text x="{x(v)}" y="{top+h+17}" font-size="11" text-anchor="middle">{v:.0f}s</text>')
    svg.append('</svg>');(root/f'timeline-{title}.svg').write_text('\n'.join(svg))
