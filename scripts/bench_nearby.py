#!/usr/bin/env python3
"""Latency of the nearby-satellite query: full scan vs PostGIS index vs Redis cache.

    python3 scripts/bench_nearby.py [http://localhost:18080]
"""
import urllib.request, time, random, statistics, sys, json
base=sys.argv[1] if len(sys.argv)>1 else "http://localhost:8080"
def run(urls):
    ts=[]
    for u in urls:
        t=time.perf_counter(); urllib.request.urlopen(u).read(); ts.append((time.perf_counter()-t)*1000)
    ts.sort(); return f"n={len(ts)} p50={statistics.median(ts):.1f}ms p95={ts[int(len(ts)*.95)-1]:.1f}ms max={ts[-1]:.1f}ms"
random.seed(1)
pts=[(round(random.uniform(-60,60),2),round(random.uniform(-180,180),2)) for _ in range(200)]
q="radiusKm=1500&limit=500"
for u in [f"{base}/api/nearby?lat=0&lon=0&{q}"]*20: urllib.request.urlopen(u).read()  # warm-up
print("scan    (propagate all, no index, no cache):", run([f"{base}/api/nearby?lat={a}&lon={b}&{q}&strategy=scan" for a,b in pts[:30]]))
print("indexed (PostGIS, distinct points = cache miss):", run([f"{base}/api/nearby?lat={a}&lon={b}&{q}" for a,b in pts[30:]]))
print("indexed (repeat point = Redis hit):", run([f"{base}/api/nearby?lat=42.36&lon=-71.06&{q}"]*200))
n=json.load(urllib.request.urlopen(f"{base}/api/nearby?lat=42.36&lon=-71.06&{q}"))
print("catalogue-wide result size at Boston:", len(n['satellites']))
