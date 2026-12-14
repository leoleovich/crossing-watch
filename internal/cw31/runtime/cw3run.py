"""Build the cw3 forecaster for one service day and produce per-issue crossing-passage forecasts.

History = Irish Rail movements of prior weekdays only (strictly before the day).  Same-day evidence = the app
capture as-of each issue.  Nothing from the evaluated day's future is used for a forecast.
"""
import os, pickle, sys
from datetime import datetime, timedelta, timezone

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import cw3hist as H
from cw3model import Forecaster, SameDay, hist_trips, CX, ST

CACHE = os.path.join(os.path.dirname(HERE), "cache")
HIST_ROOT = os.path.join(os.path.dirname(HERE), "api-raw")


def _hist_dates():
    """complete (>= 470 files) history directories (any day type), sorted"""
    out = []
    if os.path.isdir(HIST_ROOT):
        for d in sorted(os.listdir(HIST_ROOT)):
            p = os.path.join(HIST_ROOT, d)
            try:
                wd = datetime.strptime(d, "%Y-%m-%d").weekday()
            except ValueError:
                continue
            if os.path.isdir(p) and len([f for f in os.listdir(p) if f.endswith(".xml")]) >= 470 \
                    and not os.path.exists(os.path.join(p, ".incomplete")):
                out.append(d)
    return out


HIST_DATES = _hist_dates()


CAPTURE_DIRS = [os.path.join(os.path.dirname(HERE), "data"), os.path.join(os.path.dirname(HERE), "input", "data"),
                os.path.join(os.path.dirname(os.path.dirname(HERE)), "data")]


def load_capture(day):
    """normalized capture for a day: cache/cap-<day>.pkl, built from data/app-captures-<day>.jsonl.xz if missing"""
    cp = os.path.join(CACHE, f"cap-{day}.pkl")
    if not os.path.exists(cp):
        import cw3load
        for d in CAPTURE_DIRS:
            src = os.path.join(d, f"app-captures-{day}.jsonl.xz")
            if os.path.exists(src):
                os.makedirs(CACHE, exist_ok=True)
                R = cw3load.load(src)
                pickle.dump(R, open(cp, "wb"), protocol=pickle.HIGHEST_PROTOCOL)
                return R
        raise SystemExit(f"no capture for {day}: put app-captures-{day}.jsonl.xz in one of {CAPTURE_DIRS}")
    return pickle.load(open(cp, "rb"))


def day_type(day):
    """weekday / Saturday / Sunday: history is only taken from days of the same type (different timetables)"""
    wd = datetime.strptime(day, "%Y-%m-%d").weekday()
    return "wk" if wd < 5 else ("sat" if wd == 5 else "sun")


def day0(day):
    return int(datetime.strptime(day, "%Y-%m-%d").replace(tzinfo=timezone.utc).timestamp())


class Day:
    def __init__(self, day, nhist=26, params=None, use_same=True, hist_only_dates=None, fresh_rule=True, use_cons=True,
                 stale_slack=150, head_sweep=False, head_horizon=720, R=None, allow_sealed=False,
                 day_schedule=True):
        # (Dec 11+ was sealed until the owner released it on Dec 14)
        self.day = day
        self.R = R if R is not None else load_capture(day)
        # weekdays learn from weekdays; weekends (only a handful of prior Saturdays/Sundays) learn from all recent
        # days -- measured on Sat Dec 12: all-type 30-min error 96 s vs Saturday-only 132 s; on weekdays
        # weekday-only is slightly better (Dec 9/11/14)
        if day_type(day) == "wk":
            dates = hist_only_dates or [d for d in HIST_DATES if d < day and day_type(d) == "wk"]
        else:
            dates = hist_only_dates or [d for d in HIST_DATES if d < day]
        hd = []
        for d in dates[-nhist:]:
            D = H.hist(d)
            if D:
                hd.append((d, D))
        self.hist_dates = [d for d, _ in hd]
        # static routes/schedules per train code from the most recent prior day that ran it
        self.routes = {}
        for d, D in hd:
            z = day0(d)
            for tid, r in D.items():
                code = r["code"]
                seq = [s["code"] for s in r["stops"]]
                sch = {s["code"]: ((s["sa"] - z) if s["sa"] else 0, (s["sd"] - z) if s["sd"] else 0) for s in r["stops"]}
                self.routes[code] = (seq, sch, r["origin"], r["dn"])
        # the day's own published schedule (scheduled times only; known in advance) overrides prior-day routes,
        # so a timetable change (new timetable from Dec 13) does not leave stale schedules and origins
        self.day_schedule = False
        if day_schedule:
            Dd = H.hist(day)
            if Dd:
                z = day0(day)
                for tid, r in Dd.items():
                    seq = [s["code"] for s in r["stops"]]
                    sch = {s["code"]: ((s["sa"] - z) if s["sa"] else 0, (s["sd"] - z) if s["sd"] else 0)
                           for s in r["stops"]}
                    self.routes[r["code"]] = (seq, sch, r["origin"], r["dn"])
                self.day_schedule = True
        self.F = Forecaster([hist_trips(D) for _, D in hd], None, params)
        self.SD = SameDay(self.R, H.NAMES, self.routes, fresh_rule=fresh_rule, stale_slack=stale_slack) if use_same else None
        self.use_cons = use_cons
        self.head_sweep = head_sweep
        self.head_horizon = head_horizon
        self.F.S = self.SD
        self.z = day0(day)

    def sched(self, tid, code_st):
        s = self.R["sched"].get((tid, code_st))
        if s:
            return s
        r = self.routes.get(tid.split("|")[0])
        if r and code_st in r[1]:
            a, d = r[1][code_st]
            return ((self.z + a) if a else 0, (self.z + d) if d else 0)
        return None

    def train_forecast(self, n, tid, targets=None):
        R = self.R
        av = R["av"][n]
        m = R["meta"].get(tid) or {}
        dn = m.get("direction")
        if dn not in ("N", "S"):
            return {}, None
        code = tid.split("|")[0]
        kind = "DART" if code.startswith("E") else "other"
        seq = self.SD.seq_of(tid)
        if not seq:
            return {}, None
        sched = {}
        for c in seq:
            s = self.sched(tid, c)
            if s:
                sched[c] = s
        targets = targets or ([("cx", cx) for cx in CX] + [("GCDK", "A"), ("GCDK", "D"), ("SIDNY", "D")])
        anc = self.SD.anchor(tid, av)
        source = "event"
        if anc is None:
            st = R["state"][n].get(tid) or {}
            org = seq[0]
            sd = sched.get(org, (0, 0))[1]
            if not sd:
                return {}, None
            running = st.get("status") == "R" and st.get("lat")
            # no evidence at all: abstain if the corridor entry is soon (ghost control), else schedule + typical delay
            late = self.origin_lateness(code, org, sd, av)
            t0 = max(sd + late, av)
            if not running and st.get("status") != "N":
                cor = [c for c in seq if c in ST]
                entry = sched.get(cor[0], (0, 0))[0] if cor else 0
                if entry and entry - av < 900:
                    return {}, "abstain"
            anc = (org, "D", t0)
            source = "origin"
            fc = self.F.predict_train(tid, t0, anc, seq, dn, kind, sched, targets)
        else:
            st = R["state"][n].get(tid) or {}
            rows = [b for b in R["boards"][n].get(tid, []) if b[4]]
            soft_t = max((b[4] for b in rows), default=av)
            cons = []
            # movement feed: corridor events not stamped by lastDetail happened after it (minus recording lag)
            ld = st.get("lastDetail") or 0
            if ld and not st.get("movementEmpty"):
                pos = {c: i for i, c in enumerate(seq)}
                ai = pos.get(anc[0], -1) * 2 + (1 if anc[1] == "D" else 0)
                for c in seq:
                    if c not in ST:
                        continue
                    for ee in ("A", "D"):
                        if pos[c] * 2 + (1 if ee == "D" else 0) <= ai:
                            continue
                        v = R["stamps"].get((tid, c, ee))
                        if not v or v[0][0] > av:
                            cons.append(((c, ee), ld - self.F.p["move_lag"], None))
                            break
                    if cons:
                        break
            # stale board events: the train reached them no later than the bound
            for ka, key, ub in self.SD.bound.get(tid, []):
                if ka <= av:
                    cons.append((key, None, ub))
            fc = self.F.predict_train(tid, av, anc, seq, dn, kind, sched, targets, soft_t=soft_t, hard=cons if self.use_cons else None)
        return fc, source

    def origin_lateness(self, code, org, sd, av):
        """median historical departure lateness of this train code at its origin, conditioned on not yet departed"""
        vals = []
        for d in self.hist_dates:
            r = H.hist(d).get(f"{code}|{datetime.strptime(d, '%Y-%m-%d').strftime('%d %b %Y')}")
            if not r:
                continue
            for s in r["stops"]:
                if s["code"] == org and s["d"] and s["sd"]:
                    vals.append(s["d"] - s["sd"])
                    break
        need = av - sd - 30
        vals = [v for v in vals if v >= need] or [max(need, 0)]
        vals.sort()
        return max(0, vals[len(vals) // 2])

    def labels(self):
        out = {}
        for tid, tr in self.SD.trips.items():
            for cx, p in tr.pas.items():
                out[(tid, cx)] = p
        return out


HEADWAY = {("lansdowne", "N"): 162, ("lansdowne", "S"): 174, ("serpentine", "N"): 188, ("serpentine", "S"): 183,
           ("sandymount", "N"): 210, ("sandymount", "S"): 180, ("sydney", "N"): 198, ("sydney", "S"): 193,
           ("merrion", "N"): 224, ("merrion", "S"): 197}
MERGE = {"S": "HWTHJ", "N": "BRAY"}


def _issue_forecast(self, n, horizon=3000, head_scale=1.0, tids=None):
    """Forecast every train at issue n, then enforce same-direction order and minimum headway per crossing."""
    R = self.R
    av = R["av"][n]
    out, prog = {}, {}
    for tid in (tids if tids is not None else R["state"][n]):
        fc, src = self.train_forecast(n, tid)
        if not fc:
            out[tid] = ({}, src)
            continue
        out[tid] = (fc, src)
        # physical progress inside the corridor (unambiguous order on one track); None outside the corridor
        anc = self.SD.anchor(tid, av)
        dn = (R["meta"].get(tid) or {}).get("direction")
        if anc and anc[0] in ST and src == "event":
            km = ST[anc[0]] + (0.05 if anc[1] == "D" else 0.0) * (1 if dn == "S" else -1)
            prog[tid] = km if dn == "S" else -km
    if head_scale <= 0:
        return out
    from cw3hist import CX as _CX
    for cx in _CX:
        for dn in ("N", "S"):
            items = []
            for tid, (fc, src) in out.items():
                if (R["meta"].get(tid) or {}).get("direction") != dn:
                    continue
                k = ("cx", cx)
                if k in fc and fc[k][0] >= av - 120:
                    items.append([fc[k][0], tid])
            if len(items) < 2:
                continue
            h = HEADWAY[(cx, dn)] * head_scale
            # unambiguous physical order on the shared line overrides predicted order
            known = sorted([it for it in items if it[1] in prog], key=lambda it: -prog[it[1]])
            for a, b in zip(known, known[1:]):
                if b[0] < a[0] + h and b[0] - av <= self.head_horizon:
                    b[0] = a[0] + h
            if self.head_sweep:
                items.sort()
                for a, b in zip(items, items[1:]):
                    if b[0] < a[0] + h:
                        b[0] = a[0] + h
            for v, tid in items:
                fc = out[tid][0]
                d = v - fc[("cx", cx)][0]
                if d:
                    fc[("cx", cx)] = [v, fc[("cx", cx)][1] + d, fc[("cx", cx)][2] + d, fc[("cx", cx)][3]]
    return out


Day.issue_forecast = _issue_forecast
