"""Analog-trip forecaster (cw3).

For a train at an issue, take its latest as-of event (station stamp, or board "Arrived/Departed X" text with
its measured lag removed), then forecast every later event and every crossing passage as the weighted median
of what *similar trips did from the same event*: same direction, same stopping pattern, similar time of day.
Analogs come from (a) earlier trains the same day, using only events visible by the issue, and (b) Irish Rail
movement history of prior weekdays. A whole analog trajectory is used, so a slow train is slow everywhere.

Conditioning: analogs whose next event would already have been reported are dropped (survival).
Floors: no departure before schedule - 30 s; a floor shift propagates to later events.
Ordering: same-direction trains keep their order; a follower's passage is at least leader passage + headway.
"""
import bisect, math
from collections import defaultdict

from cw3hist import ST, CX, bracket

BOARD_LAG = 32          # median board-text lag behind the real event (Dec 9 calibration)
NEXT_GRACE = 45         # an event may have happened this long before it is visible
TOD_SCALE = 1500.0      # time-of-day kernel scale (s)
TOD_MAX = 3600          # analogs further than this in time of day are ignored
SAME_DAY_W = 3.0        # weight multiplier for same-day analogs
SAME_DAY_HALF = 3600.0  # same-day analog recency half-life (s)
FLOOR_SLACK = 30


def wmedian(pairs):
    """pairs [(value, weight)] -> weighted median"""
    if not pairs:
        return None
    pairs = sorted(pairs)
    tot = sum(w for _, w in pairs)
    acc = 0.0
    for v, w in pairs:
        acc += w
        if acc >= tot / 2:
            return v
    return pairs[-1][0]


def wquant(pairs, q):
    pairs = sorted(pairs)
    tot = sum(w for _, w in pairs)
    acc = 0.0
    for v, w in pairs:
        acc += w
        if acc >= tot * q:
            return v
    return pairs[-1][0]


def tod(t):
    return t % 86400


def route_key(kind, stops_seq):
    """Stopping signature: DART trains all stop; others keyed by their corridor stop list."""
    if kind == "DART":
        return "DART"
    return "X:" + ",".join(stops_seq)


class Trip:
    __slots__ = ("tid", "dn", "kind", "sig", "ev", "known", "seq", "pas", "pas_known", "sched")

    def __init__(self, tid, dn, kind, seq, ev, known=None, sched=None):
        self.tid, self.dn, self.kind, self.seq = tid, dn, kind, seq   # seq: route codes in order
        self.ev = ev            # {(code, 'A'|'D'): t}
        self.known = known      # {(code, e): first time visible} for same-day trips; None for history
        self.sched = sched or {}
        cor = [c for c in seq if c in ST]
        self.sig = route_key(kind, cor)
        self.pas, self.pas_known = {}, {}
        for cx in CX:
            br = bracket(dn, CX[cx], cor)
            if not br:
                continue
            a, b = br
            da, ab = ev.get((a, "D")) or ev.get((a, "A")), ev.get((b, "A")) or ev.get((b, "D"))
            if da and ab and 0 <= ab - da <= 900:
                self.pas[cx] = da + (ab - da) * (CX[cx] - ST[a]) / (ST[b] - ST[a])
                if known is not None:
                    ka = known.get((a, "D")) or known.get((a, "A"))
                    kb = known.get((b, "A")) or known.get((b, "D"))
                    self.pas_known[cx] = max(ka or 9e18, kb or 9e18)


def hist_trips(D, kind_of=lambda code: "DART" if code.startswith("E") else "other"):
    out = []
    for tid, r in D.items():
        if not r["dn"]:
            continue
        ev, seq, sched = {}, [], {}
        for s in r["stops"]:
            c = s["code"]
            seq.append(c)
            if s["a"]:
                ev[(c, "A")] = s["a"]
            if s["d"]:
                ev[(c, "D")] = s["d"]
            sched[c] = (s["sa"], s["sd"])
        if len(ev) >= 4:
            out.append(Trip(tid, r["dn"], kind_of(r["code"]), seq, ev, None, sched))
    return out


class AnalogIndex:
    """(dn, code, e) -> trips sorted by (time of day, train id); deterministic across runs"""

    def __init__(self):
        self.ix = defaultdict(list)
        self.tods = {}

    def add(self, trip):
        for (c, e), t in trip.ev.items():
            self.ix[(trip.dn, c, e)].append((tod(t), trip.tid, trip))

    def finish(self):
        for k in self.ix:
            self.ix[k].sort(key=lambda x: (x[0], x[1]))
            self.tods[k] = [x[0] for x in self.ix[k]]

    def near(self, dn, c, e, t, span=TOD_MAX):
        v = self.ix.get((dn, c, e))
        if not v:
            return []
        ts = self.tods[(dn, c, e)]
        x = tod(t)
        lo = bisect.bisect_left(ts, x - span)
        hi = bisect.bisect_right(ts, x + span)
        return [tr for _, _, tr in v[lo:hi]]


class Forecaster:
    def __init__(self, hist_days, same_day=None, params=None):
        """hist_days: list of Trip lists from prior days. same_day: SameDay evidence object (or None)."""
        p = dict(tod_scale=TOD_SCALE, same_w=SAME_DAY_W, same_half=SAME_DAY_HALF, grace=NEXT_GRACE,
                 floor=FLOOR_SLACK, min_w=3.0, headway=75, move_lag=60, hard_eps=0.02,
                 same_code_w=3.0, pi_A=0.01, eta_A=0.074, tau_A=130.0, pi_D=0.02, eta_D=0.09, tau_D=51.0)
        p.update(params or {})
        self.p = p
        self.H = AnalogIndex()
        for trips in hist_days:
            for tr in trips:
                self.H.add(tr)
        self.H.finish()
        self.S = same_day

    # ------------------------------------------------------------------ analog prediction
    def predict_train(self, tid, av, anchor, seq, dn, kind, sched, targets, soft_t=None, hard=None, src="stamp"):
        """anchor: (code, e, t). targets: list of keys (code,e) or ('cx', name).
        soft_t: time up to which the (possibly frozen) live feed still showed the anchor state.
        hard:   (t_move, unstamped_keys) corridor events the movement feed had not reported by t_move.
        Returns {target: [median, p10, p90, n]}"""
        X, e, tX = anchor
        sig = route_key(kind, [c for c in seq if c in ST])
        p = self.p
        order = [(c, ee) for c in seq for ee in ("A", "D")]
        try:
            i0 = order.index((X, e))
        except ValueError:
            return {}
        later = order[i0 + 1:]
        soft_t = av if soft_t is None else soft_t
        elapsed = soft_t - tX
        cands = []
        code = tid.split("|")[0]
        for tr in self.H.near(dn, X, e, tX):
            if tr.sig != sig or tr.tid == tid:
                continue
            w = math.exp(-((tod(tr.ev[(X, e)]) - tod(tX)) / p["tod_scale"]) ** 2)
            if p["same_code_w"] != 1.0 and tr.tid.split("|")[0] == code:
                w *= p["same_code_w"]
            cands.append((tr, w, None))
        if self.S is not None:
            for tr in self.S.trips_near(dn, X, e, tX, av):
                if tr.sig != sig or tr.tid == tid:
                    continue
                dt = abs(tr.ev[(X, e)] - tX)
                w = p["same_w"] * 0.5 ** (dt / p["same_half"])
                cands.append((tr, w, av))
        if not cands:
            return {}
        out = {}
        # hard constraints: [(key, lo, hi)] event key must fall in [lo, hi] (movement feed / stale board bounds)
        cons = []
        for k, lo, hi in (hard or []):
            if k in later:
                cons.append((k, lo, hi))
        # three hypotheses: live & normal (survivors), feed frozen (all analogs), live & held (restart clock)
        pi = p["pi_D"] if e == "D" else p["pi_A"]
        eta = p["eta_D"] if e == "D" else p["eta_A"]
        tot = sum(w for _, w, _ in cands)
        surv, allc = [], []
        for tr, w, kav in cands:
            x0 = tr.ev[(X, e)]
            nxt = None
            for k in later:
                if k in tr.ev and (kav is None or tr.known.get(k, 9e18) <= kav):
                    nxt = tr.ev[k] - x0
                    break
            hw = 1.0
            for k, lo, hi in cons:
                if k in tr.ev:
                    v = tX + (tr.ev[k] - x0)
                    if (lo is not None and v < lo) or (hi is not None and v > hi):
                        hw *= p["hard_eps"]
            allc.append((tr, w * hw, kav))
            if nxt is None or nxt >= elapsed - p["grace"]:
                surv.append((tr, w * hw, kav))
        S = sum(w for _, w, _ in surv) / tot
        # held-in-place becomes less likely the longer the overrun (measured: frozen share rises with overrun)
        nx = []
        for tr, w, kav in cands:
            x0 = tr.ev[(X, e)]
            for k in later:
                if k in tr.ev and (kav is None or tr.known.get(k, 9e18) <= kav):
                    nx.append((tr.ev[k] - x0, w))
                    break
        med_next = wmedian(nx) if nx else 0.0
        over = max(0.0, elapsed - med_next)
        tau = p["tau_D"] if e == "D" else p["tau_A"]
        wM, wF, wH = (1 - pi - eta) * S, pi, eta * math.exp(-over / tau)
        z = wM + wF + wH
        pool = []
        for tr, w, kav in surv:
            pool.append((tr, w * wM / z, kav, 0.0))
        for tr, w, kav in allc:
            pool.append((tr, w * wF / z, kav, 0.0))
        hshift = max(0.0, elapsed - p["grace"])
        for tr, w, kav in allc:
            pool.append((tr, w * wH / z, kav, hshift))
        surv = pool
        for tg in targets:
            vals = []
            for tr, w, kav, shift in surv:
                if tg[0] == "cx":
                    v = tr.pas.get(tg[1])
                    if v is None or (kav is not None and tr.pas_known.get(tg[1], 9e18) > kav):
                        continue
                else:
                    v = tr.ev.get(tg)
                    if v is None or (kav is not None and tr.known.get(tg, 9e18) > kav):
                        continue
                off = v - tr.ev[(X, e)]
                if off < 0:
                    continue
                vals.append((tX + off + shift, w))
            if not vals or sum(w for _, w in vals) < 1e-6:
                continue
            out[tg] = [wmedian(vals), wquant(vals, 0.1), wquant(vals, 0.9), len(vals)]
        # schedule floors: departures never before schedule - slack; shift propagates downstream
        shift, cum = 0.0, {}
        for c in seq:
            for ee in ("A", "D"):
                k = (c, ee)
                if k in out:
                    out[k][0] += shift
                    if ee == "D" and c in sched and sched[c][1]:
                        fl = sched[c][1] - p["floor"]
                        if out[k][0] < fl:
                            shift += fl - out[k][0]
                            out[k][0] = fl
                cum[k] = shift
        if shift:
            cor = [c for c in seq if c in ST]
            for cx in CX:
                k = ("cx", cx)
                if k not in out:
                    continue
                br = bracket(dn, CX[cx], cor)
                if br:
                    out[k][0] += cum.get((br[0], "D"), 0.0)
        return out


class SameDay:
    """As-of evidence for one service day from a cw3load capture R (+ station-name map for board text)."""

    def __init__(self, R, names, routes, kind_of=lambda code: "DART" if code.startswith("E") else "other", fresh_rule=True, stale_slack=150):
        self.R = R
        self.stale_slack = stale_slack
        self.routes = routes            # {code: (seq, sched_by_code_offsets)} from prior-day history
        self.meta = R["meta"]
        ev = defaultdict(dict)          # tid -> {(code,e): [(known_at, t)]}  revisions
        for (tid, c, e), v in R["stamps"].items():
            ev[tid].setdefault((c, e), []).extend(v)
        # board text events: (known_at, t, fresh). fresh = transition seen promptly after the previous state
        self.bound = defaultdict(list)    # tid -> [(known_at, key, upper_bound_time)] for non-fresh board events
        last = {}
        for n in R["issues"]:
            avn = R["av"][n]
            for tid, rows in R["boards"][n].items():
                rows = [r for r in rows if r[5] and r[4]]
                if not rows:
                    continue
                r = max(rows, key=lambda r: r[4])
                txt, src = r[5], r[4]
                prev = last.get(tid)
                if prev and prev[0] == txt:
                    last[tid] = (txt, prev[1], src, prev[3])
                    continue
                kind, _, nm = txt.partition(" ")
                code = names.get(nm)
                e = "A" if kind == "Arrived" else "D"
                seq = self.seq_of_static(tid)
                pos = self._pos(seq, code, e)
                if code is None or kind not in ("Arrived", "Departed") or pos is None:
                    last[tid] = (txt, src, src, prev[3] if prev else None)
                    continue
                ppos = prev[3] if prev else None
                if ppos is not None and pos <= ppos:
                    continue                          # never move backwards on a stale row
                fresh = True
                if prev and ppos is not None:
                    held = src - prev[1]              # how long the previous state was displayed
                    step = self._sched_step(tid, seq, ppos, pos)
                    fresh = held <= step + self.stale_slack
                last[tid] = (txt, src, src, pos)
                if fresh or not fresh_rule:
                    lst = ev[tid].setdefault((code, e), [])
                    if not any(x[0] <= avn for x in lst):
                        lst.append((avn, src - BOARD_LAG))
                else:
                    self.bound[tid].append((avn, (code, e), src - 13))
        self.ev = {}
        for tid, d in ev.items():
            self.ev[tid] = {k: sorted(v) for k, v in d.items()}
        self.kind_of = kind_of
        # same-day trips (final values, with first-known times) for analogs
        self.trips = {}
        self.ix = defaultdict(list)
        for tid, d in self.ev.items():
            m = self.meta.get(tid) or {}
            dn = m.get("direction")
            if dn not in ("N", "S"):
                continue
            code = tid.split("|")[0]
            seq = self.seq_of(tid)
            fin = {k: v[-1][1] for k, v in d.items()}
            known = {k: v[0][0] for k, v in d.items()}
            tr = Trip(tid, dn, kind_of(code), seq, fin, known)
            self.trips[tid] = tr
            for k, t in fin.items():
                self.ix[(dn,) + k].append((t, tr))
        for k in self.ix:
            self.ix[k].sort(key=lambda x: x[0])

    def seq_of_static(self, tid):
        return self.seq_of(tid)

    @staticmethod
    def _pos(seq, code, e):
        if code not in seq:
            return None
        return seq.index(code) * 2 + (1 if e == "D" else 0)

    def _sched_step(self, tid, seq, p0, p1):
        r = self.routes.get(tid.split("|")[0])
        if not r:
            return 180
        def t(pos):
            c = seq[pos // 2]
            a, d = r[1].get(c, (0, 0))
            return (d or a) if pos % 2 else (a or d)
        a, b = t(p0), t(p1)
        return max(30, b - a) if a and b else 180

    def seq_of(self, tid):
        code = tid.split("|")[0]
        if code in self.routes:
            return self.routes[code][0]
        cor = [c for (t, c) in self.R["kind"] if t == tid]
        dn = (self.meta.get(tid) or {}).get("direction")
        return sorted(cor, key=lambda c: ST.get(c, 0), reverse=(dn == "N"))

    def trips_near(self, dn, c, e, t, av, back=3 * 3600):
        v = self.ix.get((dn, c, e), [])
        lo = bisect.bisect_left(v, (t - back,), key=None) if False else 0
        out = []
        for tt, tr in v:
            if tt < t - back or tt > av:
                continue
            if tr.known.get((c, e), 9e18) <= av:
                out.append(tr)
        return out

    def anchor(self, tid, av):
        """latest-known event along the route at av: (code, e, t) or None"""
        d = self.ev.get(tid)
        if not d:
            return None
        seq = self.seq_of(tid)
        pos = {c: i for i, c in enumerate(seq)}
        best = None
        for (c, e), v in d.items():
            if c not in pos:
                continue
            val = None
            for ka, t in v:
                if ka <= av:
                    val = t
            if val is None:
                continue
            key = (pos[c] * 2 + (1 if e == "D" else 0))
            if best is None or key > best[0]:
                best = (key, c, e, val)
        return best[1:] if best else None
