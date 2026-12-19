#!/usr/bin/env python3
import csv,html,json,pathlib,datetime
root=pathlib.Path(__file__).resolve().parent.parent
rows=[]
for p in (root/'results').glob('*/docker-stats.jsonl'):
    for line in p.read_text().splitlines():
        r=json.loads(line)
        for c in r['containers']:
            if c['Name']=='food-platform-observe-mock-externals-1':rows.append((r['timestamp'],p.parent.name,float(c['MemPerc'].rstrip('%')),c['MemUsage']))
rows.sort(); first=rows[0][0]; last=rows[-1][0]
with (root/'results/mock-memory-history.csv').open('w',newline='') as f:
    writer=csv.writer(f);writer.writerow(['utc_epoch','run','memory_pct','memory_usage']);writer.writerows(rows)
w,h=1120,440;l,t=75,65; cw,ch=1010,300
x=lambda sec:l+cw*(sec-first)/(last-first); y=lambda v:t+ch*(1-v/105)
svg=[f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}"><rect width="100%" height="100%" fill="white"/><text x="{l}" y="28" font-family="Arial" font-size="20">mock-externals memory — Docker working set (% of 64 MiB limit)</text><text x="{l}" y="48" font-family="Arial" font-size="12">UTC · individual Docker stats samples · results/mock-memory-history.csv</text>']
for v in [0,20,40,60,80,95,100]:
    yy=y(v);c='#dc2626' if v==95 else '#d5dbe2';svg.append(f'<path d="M{l} {yy} H{l+cw}" stroke="{c}" stroke-dasharray="{5 if v==95 else 0}"/><text x="{l-8}" y="{yy+4}" font-size="11" text-anchor="end">{v}%</text>')
for i in range(7):
    sec=first+(last-first)*i/6;svg.append(f'<text x="{x(sec)}" y="{t+ch+18}" font-size="11" text-anchor="middle">{datetime.datetime.fromtimestamp(sec,datetime.timezone.utc).strftime("%H:%M")}</text>')
for sec,name,percent,_ in rows:
    color='#dc2626' if percent>=95 else '#2563eb';svg.append(f'<circle cx="{x(sec)}" cy="{y(percent)}" r="2.3" fill="{color}"><title>{html.escape(name)} {percent:.2f}%</title></circle>')
svg.append('</svg>');(root/'charts/mock-memory-history.svg').write_text('\n'.join(svg))
