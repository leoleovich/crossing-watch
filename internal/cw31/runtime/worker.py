"""Private stdin/stdout adapter for the frozen cw3.1 model. No network or capture files."""
import lzma
import json
import math
import os
import sys
from datetime import datetime, timezone

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import cw3hist as hist
import cw3run
from cw3load import _reduce, _src
from cw3model import SameDay
from live_gate import GateForecaster, visible_passage, _COR

BASE = os.path.dirname(os.path.abspath(__file__))


class Service:
    def __init__(self):
        with lzma.open(os.path.join(BASE, "history.xz"), "rt") as f:
            seed = json.load(f)
        hist.NAMES.update(seed["names"])
        dates, templates, decoded = seed["days"], seed["templates"], {}

        def historical(day):
            if day not in decoded:
                z = cw3run.day0(day)
                tag = datetime.strptime(day, "%Y-%m-%d").strftime("%d %b %Y")
                out = {}
                for ti, observed in dates.get(day, []):
                    code, dn, origin, seq = templates[ti]
                    stops = []
                    for i, (station, a, d) in enumerate(seq):
                        sa, sd = (z + a if a else 0), (z + d if d else 0)
                        ref = sa or sd or z
                        da, dd = observed[2*i:2*i+2]
                        stops.append(dict(code=station, sa=sa, sd=sd, a=ref+da if da is not None else 0,
                                          d=ref+dd if dd is not None else 0))
                    out[f"{code}|{tag}"] = dict(code=code, dn=dn, origin=origin, stops=stops)
                decoded[day] = out
            return decoded[day]

        hist.hist = historical
        cw3run.HIST_DATES = sorted(dates)
        with open(os.path.join(BASE, "params.json"), encoding="utf-8") as f:
            terms = json.load(f)
        self.over = terms["gate_params"]
        self.theta = terms["theta"]
        self.day = self.D = self.offset = None

    def reset(self, day):
        self.day = day
        self.R = dict(issues=[], av={}, version={}, app={}, appwin={}, state={}, plan={}, boards={}, sched={}, kind={}, meta={}, stamps={})
        self.D = cw3run.Day(day, R=self.R, allow_sealed=True, day_schedule=False, use_same=False)
        if len(self.D.hist_dates) < 10:
            raise ValueError("not enough public movement history")

    def update(self, snapshot, compute=True):
        epoch = snapshot["epoch"]
        offset = snapshot.get("utcOffset", 0)
        n = epoch + offset
        day = datetime.fromtimestamp(n, timezone.utc).date().isoformat()
        if self.day != day or self.offset != offset:
            self.reset(day)
            self.offset = offset
        def wall(t):
            return t + offset if t else 0
        R, D = self.R, self.D
        available = snapshot["available"]
        trains = snapshot.get("trains") or []
        if not available or not trains:
            return dict(epoch=epoch, available=False)
        if R["issues"] and n <= R["issues"][-1]:
            raise ValueError("non-increasing issue clock")
        R["issues"].append(n)
        R["av"][n] = n
        R["state"] = {n: {}}
        R["plan"] = {n: {}}
        R["boards"][n] = {}
        for t in sorted(trains, key=lambda a: a["id"]):
            tid = t["id"]
            code = t["code"]
            R["meta"].setdefault(tid, {k: t.get(k) for k in ("code", "direction", "kind", "origin", "destination")})
            R["state"][n][tid] = _reduce(t)
            for k in ("lastDetail", "lastCurrent", "lastEvent", "lastBoard"):
                R["state"][n][tid][k] = wall(R["state"][n][tid][k])
            R["boards"][n][tid] = [(b.get("station"), wall(b.get("seen")), wall(b.get("expectedArrival")),
                                    wall(b.get("expectedDeparture")), _src(b.get("sourceTime")), b.get("lastLocation") or "")
                                   for b in t.get("boards") or []]
            stops = t.get("stops") or []
            for s in stops:
                c = s["Code"]
                R["kind"][(tid, c)] = s.get("Kind")
                a, d = wall(s.get("ScheduledA")), wall(s.get("ScheduledD"))
                if a or d:
                    R["sched"][(tid, c)] = (a or d, d or a)
                for e, f in (("A", "Arrival"), ("D", "Departure")):
                    v = wall(s.get(f))
                    if v and v <= n + 5:
                        vlist = R["stamps"].setdefault((tid, c, e), [])
                        if all(x[1] != v for x in vlist):
                            vlist.append((n, v))
            route = (snapshot.get("routes") or {}).get(tid)
            if route:
                route = sorted(route, key=lambda s: (s["Order"], s["Code"]))
                seq = list(dict.fromkeys(s["Code"] for s in route))
                schedule = {s["Code"]: ((wall(s["ScheduledA"])-D.z) if s["ScheduledA"] else 0,
                                        (wall(s["ScheduledD"])-D.z) if s["ScheduledD"] else 0) for s in route}
                # Current route ordering and scheduled times only; never use future movements.
                D.routes[code] = (seq, schedule, t.get("origin"), t.get("direction"))
        if not compute:
            return dict(epoch=epoch, available=True)
        D.SD = D.F.S = SameDay(R, hist.NAMES, D.routes)
        _COR.clear()
        forecast = D.issue_forecast(n)
        # Pass the same forecast to the original barrier code, including its headway corrections.
        D.issue_forecast = lambda issue, **kwargs: forecast
        try:
            gf = GateForecaster(D, over=self.over, theta=self.theta, enforce_cycles=True)
            raw = gf.at(n)
            held = (getattr(gf, "held", None) or {}).get(n, {})
        finally:
            del D.issue_forecast
        byid = {t["id"]: t for t in trains}
        result = {}
        for cx, windows in raw.items():
            items = []
            for a, b, ids, unsupported in windows:
                if not math.isfinite(a) or not math.isfinite(b) or b <= n or a >= n+3600:
                    continue
                aa, bb = round(a-offset), round(b-offset)
                # Expiry must use the same whole-second clock as the Go validator.
                if bb <= epoch:
                    continue
                members = []
                for tid in ids:
                    fc, src = forecast.get(tid, ({}, None))
                    q = fc.get(("cx", cx))
                    t = byid[tid]
                    actual = visible_passage(R, tid, cx, n)
                    eta = actual if actual is not None else (q[0] if q else None)
                    if actual is None and tid in held.get(cx, {}):
                        eta = held[cx][tid]   # queue hold moves the train ETA with its barrier cycle (CW-08)
                    if eta is None:
                        raise ValueError("missing ETA for barrier member")
                    members.append(dict(id=tid, code=t["code"], direction=t["direction"], kind=t["kind"],
                                        eta=round(eta-offset), uncertainty=round((q[2]-q[1])/2) if q else 0,
                                        basis="cw3.1"))
                if bb <= aa:
                    raise ValueError("nonpositive barrier interval")
                if items and items[-1]["end"] > aa:
                    raise ValueError("overlapping barrier intervals")
                gap = aa-items[-1]["end"] if items else 0
                item = dict(start=aa, end=bb, riskStart=aa, riskEnd=bb, trains=members,
                            nominalCount=len(members), estimatedBreakBefore=gap if 20 <= gap <= 60 else 0)
                if unsupported:
                    item["gateForecastUnavailable"] = True
                    item["nominalCount"] = 0
                    item["candidateTrains"] = members
                    item["trains"] = []
                    item["estimatedBreakBefore"] = 0
                elif items and items[-1].get("gateForecastUnavailable"):
                    item["estimatedBreakBefore"] = 0
                items.append(item)
            result[cx] = items
        return dict(epoch=epoch, available=True, windows=result)


def main():
    svc = Service()
    print('{"ready":true}', flush=True)
    for line in sys.stdin:
        try:
            out = svc.update(json.loads(line))
        except (ValueError, KeyError, TypeError, ArithmeticError, IndexError) as e:
            out = dict(available=False, error=str(e))
        print(json.dumps(out, allow_nan=False, separators=(",", ":")), flush=True)


if __name__ == "__main__":
    main()
