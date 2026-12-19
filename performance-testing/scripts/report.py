#!/usr/bin/env python3
import csv, datetime, html, json, math, pathlib, statistics

root=pathlib.Path(__file__).resolve().parent.parent
runs=sorted((root/'results').glob('*/summary.json'),key=lambda p:json.loads(p.read_text())['interval']['start'])
if not runs: raise SystemExit('no completed measurements')
charts=root/'charts'; charts.mkdir(exist_ok=True)
results=[]
for path in runs:
    s=json.loads(path.read_text()); i=s['interval']; conf=s['config']; name=path.parent.name
    stats=[]
    if (path.parent/'docker-stats.jsonl').exists():
        stats=[json.loads(line) for line in (path.parent/'docker-stats.jsonl').read_text().splitlines()]
    cpu=max((float(c['CPUPerc'].rstrip('%')) for row in stats for c in row['containers']),default=None)
    mem=max((float(c['MemPerc'].rstrip('%')) for row in stats for c in row['containers']),default=None)
    def peak(metric):
        p=path.parent/'prometheus'/f'{metric}.json'
        if not p.exists():return None
        values=[float(v[1]) for row in json.loads(p.read_text())['data']['result'] for v in row['values'] if math.isfinite(float(v[1]))]
        return max(values,default=None)
    results.append(dict(run=name,profile=conf['profile'],model=conf['model'],target=conf['rate'],seconds=conf['seconds'],actual=s['iteration_rate'],rps=s['rps'],vu=i['peak'],orders=i['orders'],closed=i['closed'],matched=i['matched'],order_rate=s['orders_per_second'],p50=s['p50'],p95=s['p95'],p99=s['p99'],error_pct=s['error_rate']*100,dropped_pct=i['dropped']/max(1,i['planned'])*100,success_pct=i['success']/max(1,i['planned'])*100,cpu_pct=cpu,mem_pct=mem,lag=peak('kafka_lag'),outbox=peak('outbox'),db_wait=peak('db_wait'),slo=s['slo_provisional'],stop=i['stop'],paid_p95=s['payment_e2e_p95'],paid_p99=s['payment_e2e_p99']))
with (root/'results'/'summary.csv').open('w',newline='') as f:
    w=csv.DictWriter(f,fieldnames=results[0].keys());w.writeheader();w.writerows(results)

def fmt(v):
    if v is None:return 'Н/И'
    if isinstance(v,bool):return 'да' if v else 'нет'
    return f'{v:.2f}' if isinstance(v,float) else str(v)

def chart(filename,title,unit,series,threshold=None):
    colors=['#2563eb','#d97706','#16a34a','#dc2626']; width=1100;height=480; l=82;r=30;t=68;b=120; w=width-l-r; h=height-t-b
    vals=[v for _,values in series for v in values if v is not None]; limit=max(vals+[threshold or 0,1])*1.15
    n=len(results); dx=w/max(n-1,1); x=lambda i:l+i*dx; y=lambda v:t+h*(1-v/limit)
    svg=[f'<svg xmlns="http://www.w3.org/2000/svg" width="{width}" height="{height}" viewBox="0 0 {width} {height}">','<rect width="100%" height="100%" fill="white"/>',f'<text x="{l}" y="30" font-family="Arial" font-size="20" font-weight="bold">{html.escape(title)}</text>',f'<text x="{l}" y="50" font-family="Arial" font-size="12">{html.escape(unit)} · Compose food-platform-observe · results/summary.csv</text>']
    for i in range(6):
        v=limit*i/5; yy=y(v);svg.append(f'<path d="M{l} {yy} H{width-r}" stroke="#d5dbe2"/><text x="{l-8}" y="{yy+4}" text-anchor="end" font-family="Arial" font-size="11">{v:.1f}</text>')
    for idx, (name,values) in enumerate(series):
        color=colors[idx%len(colors)]; points=' '.join(f'{x(i)},{y(v)}' for i,v in enumerate(values) if v is not None)
        svg.append(f'<polyline points="{points}" fill="none" stroke="{color}" stroke-width="2"/>')
        for i,v in enumerate(values):
            if v is not None:svg.append(f'<circle cx="{x(i)}" cy="{y(v)}" r="3" fill="{color}"><title>{html.escape(results[i]["run"])}: {v:.3f}</title></circle>')
        svg.append(f'<text x="{l+idx*230}" y="{height-15}" fill="{color}" font-family="Arial" font-size="13">{html.escape(name)}</text>')
    if threshold is not None:svg.append(f'<path d="M{l} {y(threshold)} H{width-r}" stroke="#dc2626" stroke-dasharray="5 5"/><text x="{l+5}" y="{y(threshold)-5}" fill="#dc2626" font-size="11">SLO {threshold}</text>')
    for i,row in enumerate(results):
        label=row['run'].rsplit('-',1)[0];svg.append(f'<text transform="translate({x(i)},{t+h+10}) rotate(55)" font-family="Arial" font-size="10">{html.escape(label)}</text>')
    svg.append('</svg>');(charts/filename).write_text('\n'.join(svg))

chart('throughput.svg','Интенсивность по завершенным прогонам','операций/с',[(n,[r[k] for r in results]) for n,k in [('HTTP RPS','rps'),('Цель (итераций/с)','target'),('Факт (итераций/с)','actual'),('Закрытые заказы/с','order_rate')]])
chart('latency.svg','Распределение HTTP latency','мс',[(n,[r[k] for r in results]) for n,k in [('p50','p50'),('p95','p95'),('p99','p99')]])
chart('errors.svg','Ошибки и пропущенные итерации','%',[(n,[r[k] for r in results]) for n,k in [('HTTP ошибки','error_pct'),('Dropped','dropped_pct')]],.5)
chart('resource.svg','Максимумы по контейнерам','CPU % одного ядра / RAM % лимита',[(n,[r[k] for r in results]) for n,k in [('CPU','cpu_pct'),('RAM','mem_pct')]])
chart('business.svg','Сверка заказов','количество',[(n,[r[k] for r in results]) for n,k in [('Созданы','orders'),('Закрыты','closed'),('Сверены PSP','matched')]])
chart('lag.svg','Максимальный backlog на интервале','записей',[(n,[r[k] for r in results]) for n,k in [('Kafka lag','lag'),('Outbox','outbox')]])
chart('payment-e2e.svg','Автоматический E2E до оплаты','мс',[(n,[r[k] for r in results]) for n,k in [('p95','paid_p95'),('p99','paid_p99')]],5000)
head=['Прогон','Профиль','Цель ит/с','Факт ит/с','HTTP RPS','VU max','Закрытые заказ/с','p95/p99 мс','Ошибки %','Dropped %','CPU/RAM % max','Lag/outbox','SLO']
lines=['| '+' | '.join(head)+' |','|'+'|'.join(['---']*len(head))+'|']
for r in results:
    columns=[f"[{r['run']}](results/{r['run']}/summary.json)",r['profile'],r['target'],fmt(r['actual']),fmt(r['rps']),r['vu'],fmt(r['order_rate']),f"{fmt(r['p95'])}/{fmt(r['p99'])}",fmt(r['error_pct']),fmt(r['dropped_pct']),f"{fmt(r['cpu_pct'])}/{fmt(r['mem_pct'])}",f"{fmt(r['lag'])}/{fmt(r['outbox'])}",fmt(r['slo'])]
    lines.append('| '+' | '.join(map(str,columns))+' |')
(root/'results-table.md').write_text('\n'.join(lines)+'\n')
print('Completed runs',len(results))
