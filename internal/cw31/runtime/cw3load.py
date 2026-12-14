"""Unified as-issued loader for the raw Dec 8-10 app captures (data/app-captures-YYYY-MM-DD.jsonl.xz).

One record per distinct app issue (bundle.forecast.fetched). Availability = earliest serverTime seen
for that issue, so anything we compute "at" an issue never uses a later view than the app served.

Output (pickle, one per day) -> dict:
  issues   sorted [issue]
  av       {issue: availability epoch}
  version  {issue: app version}
  app      {issue: {cx: [(tid, eta, dir, window_index)]}}
  appwin   {issue: {cx: [(start, end, [tid])]}}
  state    {issue: {tid: reduced state}}         reduced: see _reduce
  plan     {issue: {tid: {code: (A, D, actualA, actualD)}}}
  boards   {issue: {tid: [(station, seen, expA, expD, srcTime, lastLocation)]}}
  stamps   {(tid, code, 'A'|'D'): sorted [(first_av_seen, event_time)]}   all revisions
  sched    {(tid, code): (schedA, schedD)}
  kind     {(tid, code): 'O'|'S'|'T'|'D'...}
  meta     {tid: dict(code, direction, kind, origin, destination)}
Usage: python3 -I cw3load.py <captures.jsonl.xz> <out.pkl>
"""
import json, lzma, pickle, sys
from collections import defaultdict
from datetime import datetime, timezone


def _src(s):
    if not s:
        return 0
    try:
        return int(datetime.strptime(s[:19], "%Y-%m-%dT%H:%M:%S").replace(tzinfo=timezone.utc).timestamp())
    except ValueError:
        return 0


def _reduce(t):
    return dict(state=t.get("state"), lastDetail=t.get("lastDetail") or 0, lastCurrent=t.get("lastCurrent") or 0,
                lastEvent=t.get("lastEvent") or 0, lastBoard=t.get("lastBoard") or 0,
                lastLocation=t.get("lastLocation"), delay=t.get("delaySeconds"), dwell=t.get("dwellSeconds"),
                lat=t.get("reportedLat"), lon=t.get("reportedLon"), status=t.get("currentStatus"),
                movementEmpty=t.get("movementEmpty"))


def load(path):
    R = dict(issues=[], av={}, version={}, app={}, appwin={}, state={}, plan={}, boards={}, sched={}, kind={},
             meta={})
    stamps = defaultdict(dict)  # key -> {event_time: first_av}
    for line in lzma.open(path, "rt", encoding="utf-8"):
        row = json.loads(line)
        b = row["bundle"]
        fc = b.get("forecast") or {}
        n = fc.get("fetched")
        if not n:
            continue
        sv = b.get("serverTime") or n
        if not (0 <= sv - n <= 180):
            continue
        if n in R["av"]:
            if sv < R["av"][n]:
                R["av"][n] = sv
            # stamps can still be first-seen in a repeated issue: never earlier than its own availability
        else:
            R["av"][n] = sv
            R["version"][n] = b.get("version")
            app, aw = {}, {}
            for cx, ws in (fc.get("windows") or {}).items():
                a, w2 = [], []
                for j, w in enumerate(ws):
                    ids = []
                    for t in w.get("trains", []):
                        if t.get("id"):
                            ids.append(t["id"])
                            if t.get("eta"):
                                a.append((t["id"], t["eta"], t.get("direction"), j))
                    w2.append((w.get("start"), w.get("end"), ids))
                app[cx], aw[cx] = a, w2
            R["app"][n], R["appwin"][n] = app, aw
            st, pl, bd = {}, {}, {}
            for t in b.get("trains", []):
                tid = t["id"]
                st[tid] = _reduce(t)
                if tid not in R["meta"]:
                    R["meta"][tid] = dict(code=t.get("code"), direction=t.get("direction"), kind=t.get("kind"),
                                          origin=t.get("origin"), destination=t.get("destination"))
                pl[tid] = {p["Code"]: (p.get("A") or 0, p.get("D") or 0, bool(p.get("ActualA")),
                                       bool(p.get("ActualD"))) for p in t.get("plan") or []}
                bd[tid] = [(x.get("station"), x.get("seen") or 0, x.get("expectedArrival") or 0,
                            x.get("expectedDeparture") or 0, _src(x.get("sourceTime")), x.get("lastLocation") or "")
                           for x in t.get("boards") or []]
            R["state"][n], R["plan"][n], R["boards"][n] = st, pl, bd
        avn = sv
        for t in b.get("trains", []):
            tid = t["id"]
            for s in t.get("stops") or []:
                c = s.get("Code")
                R["kind"][(tid, c)] = s.get("Kind")
                sa, sd = s.get("ScheduledA") or 0, s.get("ScheduledD") or 0
                if sa or sd:
                    R["sched"][(tid, c)] = (sa or sd, sd or sa)
                for ev, f in (("A", "Arrival"), ("D", "Departure")):
                    v = s.get(f)
                    if v:
                        d = stamps[(tid, c, ev)]
                        if v not in d or avn < d[v]:
                            d[v] = avn
    R["issues"] = sorted(R["av"])
    R["stamps"] = {k: sorted((fa, et) for et, fa in d.items()) for k, d in stamps.items()}
    return R


if __name__ == "__main__":
    R = load(sys.argv[1])
    with open(sys.argv[2], "wb") as f:
        pickle.dump(R, f, protocol=pickle.HIGHEST_PROTOCOL)
    print(sys.argv[2], "issues", len(R["issues"]), "trains", len(R["meta"]), "stamp keys", len(R["stamps"]))
