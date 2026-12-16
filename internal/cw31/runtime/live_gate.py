"""CW3.1 forecast code, extracted unchanged from gate_eval.py, without scorer dependencies."""
from collections import defaultdict
from cw3hist import bracket, ST, CX
import cw3gate

_COR = {}


def visible_passage(R, tid, cx, av):
    dn = (R["meta"].get(tid) or {}).get("direction")
    if id(R) not in _COR:
        d = defaultdict(set)
        for (t, c, e) in R["stamps"]:
            d[t].add(c)
        _COR[id(R)] = d
    cor = _COR[id(R)].get(tid, set())
    br = bracket(dn, CX[cx], cor) if dn else None
    if not br:
        return None
    a, b = br

    def known(k):
        v = R["stamps"].get(k)
        x = None
        for fa, t in v or []:
            if fa <= av:
                x = t
        return x
    da, ab = known((tid, a, "D")), known((tid, b, "A"))
    f = (CX[cx] - ST[a]) / (ST[b] - ST[a])
    if da and ab and 0 <= ab - da <= 900:
        return da + (ab - da) * f
    # already beyond the crossing but the upstream departure is not visible: estimate from the downstream stamp
    bd = known((tid, b, "D"))
    if ab or bd:
        return (ab or bd - 30) - (1 - f) * 90
    return None


class GateForecaster:
    def __init__(self, D, over=None, theta=0.5, head_scale=1.0, enforce_cycles=False):
        self.enforce_cycles = enforce_cycles
        self.D, self.over, self.theta, self.head_scale = D, over, theta, head_scale
        self.cache = {}
        self.held = {}   # issue -> {crossing: {tid: held passage}}

    MAX_SPEED = 25.0      # m/s (90 km/h): minimum travel time between adjacent crossings = distance / MAX_SPEED
    MIN_HEADWAY = 120.0   # s; a delayed train never comes closer than this behind the same-direction train ahead
                          # (observed minimum at the crossings: 138 s over 4,744 consecutive pairs)
    MAX_PASSES = 8

    def at(self, n):
        if n in self.cache:
            return self.cache[n]
        D, R = self.D, self.D.R
        av = R["av"][n]
        allf = D.issue_forecast(n, head_scale=self.head_scale)
        if not self.enforce_cycles:
            res = {cx: self._crossing(n, av, allf, cx, {}, set(), True)[0] for cx in CX}
            self.cache[n] = res
            return res
        res, held = self._consistent(n, av, allf)
        self.cache[n] = res
        self.held[n] = held
        return res

    def _consistent(self, n, av, allf):
        """Queue holds first; if they do not settle, the same progression and headway rules without holds; if that
        fails as well, the undelayed model forecast with every conflict unresolved (the v1.0.9 behaviour)."""
        self.tier = getattr(self, "tier", {})
        for tier, allow in (("holds", True), ("no-holds", False)):
            out = self._settle(n, av, allf, allow)
            if out is not None:
                self.tier[n] = tier
                return out
        self.tier[n] = "raw"
        R = self.D.R
        locked = self._locked(n, av, allf)
        res = {cx: self._crossing(n, av, allf, cx, {}, locked[cx], False)[0] for cx in sorted(CX, key=CX.get)}
        return res, {cx: {} for cx in res}

    def _locked(self, n, av, allf, with_obs=False):
        """locked[cx]: trains that cannot be held at cx (their passage or trigger is observed at cx or further along
        their way). obs[cx]: trains whose own passage or trigger at cx is observed."""
        R = self.D.R
        order = sorted(CX, key=CX.get)
        route = {"S": order, "N": order[::-1]}
        obs = {cx: self._observed(n, av, allf, cx) for cx in order}
        locked = {cx: set() for cx in order}
        for tid in R["state"][n]:
            dn = (R["meta"].get(tid) or {}).get("direction")
            if dn not in route:
                continue
            seq = route[dn]
            last = max([k for k, cx in enumerate(seq) if tid in obs[cx]], default=-1)
            for k in range(last + 1):
                locked[seq[k]].add(tid)
        return (locked, obs) if with_obs else locked

    def _travel(self, a, b):
        return abs(CX[a] - CX[b]) * 1000.0 / self.MAX_SPEED

    def _pull(self, n, av, allf, locked, obs, dirn):
        """Progression before an observed crossing (CW-07): a not-yet-observed crossing earlier on the way is never
        forecast later than the next one; such forecasts are pulled earlier (negative adjustment). Observed crossings
        are anchors and never move."""
        order = sorted(CX, key=CX.get)
        route = {"S": order, "N": order[::-1]}
        base = {cx: self._crossing(n, av, allf, cx, {}, locked[cx], False)[2] for cx in order}
        pull = {cx: {} for cx in order}
        for tid, dn in dirn.items():
            if dn not in route:
                continue
            seq = [cx for cx in route[dn] if tid in base[cx]]
            nxt, nxt_cx = None, None
            for cx in reversed(seq):
                if tid in obs[cx] or tid not in locked[cx]:
                    # an anchor already in the past without an observed passage is stale: never pull towards it,
                    # a pull must not turn an approaching train into a passed one (CW-07)
                    nxt, nxt_cx = (base[cx][tid], cx) if tid in obs[cx] and base[cx][tid] >= av else (None, None)
                    continue
                if nxt is not None:
                    target = max(nxt - self._travel(cx, nxt_cx), av)   # never into the past
                    if base[cx][tid] > target:
                        pull[cx][tid] = target - base[cx][tid]
                    nxt, nxt_cx = base[cx][tid] + pull[cx].get(tid, 0.0), cx
        return pull

    def _settle(self, n, av, allf, allow_hold):
        """Queue holds as one consistent set (CW-05/07/08): a held train is as late at every later crossing on its way,
        a delayed train never overtakes or closes within MIN_HEADWAY of the same-direction train ahead, and a train is
        never delayed at or before a crossing where its passage or closing trigger is already observed. Delays only grow
        between passes. Returns None if they do not settle within MAX_PASSES or a locked train would have to move."""
        R = self.D.R
        order = sorted(CX, key=CX.get)
        dirn = {tid: (R["meta"].get(tid) or {}).get("direction") for tid in R["state"][n]}
        route = {"S": order, "N": order[::-1]}
        locked, obs = self._locked(n, av, allf, with_obs=True)
        seen = {cx: {tid for tid in R["state"][n] if visible_passage(R, tid, cx, av) is not None} for cx in order}
        late = self._pull(n, av, allf, locked, obs, dirn)
        hw = {cx: {} for cx in order}             # delays imposed by the headway rule (carried downstream)
        for _ in range(self.MAX_PASSES):
            res, held, base = {}, {}, {}
            for cx in order:
                res[cx], held[cx], base[cx] = self._crossing(n, av, allf, cx, late[cx], locked[cx], allow_hold)
            eff = {cx: {tid: (held[cx][tid] - b if tid in held[cx] else late[cx].get(tid, 0.0))
                        for tid, b in base[cx].items()} for cx in order}
            new = {cx: dict(late[cx]) for cx in order}
            for tid, dn in dirn.items():          # progression (CW-07): never earlier than at the crossing before
                if dn not in route:
                    continue
                run, prev, pcx = 0.0, None, None  # run: hold/headway delay carried downstream in full
                for cx in route[dn]:
                    if tid not in base[cx]:
                        continue
                    floor = prev + self._travel(pcx, cx) if prev is not None else None   # not faster than MAX_SPEED
                    if tid in seen[cx]:            # observed passage: a fixed anchor
                        run, prev, pcx = 0.0, base[cx][tid], cx
                        continue
                    if tid in locked[cx]:          # cannot be held here; only progression may move its passage
                        if floor is not None and floor - base[cx][tid] > new[cx].get(tid, 0.0) + 1e-9:
                            new[cx][tid] = floor - base[cx][tid]
                        run, prev, pcx = 0.0, base[cx][tid] + new[cx].get(tid, 0.0), cx
                        continue
                    need = max(run, floor - base[cx][tid] if floor is not None else 0.0)
                    if need > new[cx].get(tid, 0.0) + 1e-9:
                        new[cx][tid] = need
                    hold = held[cx][tid] - base[cx][tid] if tid in held[cx] else 0.0
                    run = max(run, hold, hw[cx].get(tid, 0.0))
                    prev, pcx = base[cx][tid] + max(eff[cx][tid], new[cx].get(tid, 0.0)), cx
            ok = True
            for cx in order:                      # no overtaking, MIN_HEADWAY behind the train ahead
                for dn in ("N", "S"):
                    ts = sorted((b, tid) for tid, b in base[cx].items() if dirn.get(tid) == dn)
                    for (b0, t0), (b1, t1) in zip(ts, ts[1:]):
                        e0 = b0 + max(eff[cx][t0], new[cx].get(t0, 0.0))
                        need = e0 + min(self.MIN_HEADWAY, b1 - b0) - b1
                        if need > max(eff[cx][t1], new[cx].get(t1, 0.0)) + 1e-6:
                            if t1 in locked[cx]:
                                ok = False
                            else:
                                new[cx][t1] = need
                                hw[cx][t1] = max(hw[cx].get(t1, 0.0), need)
            if not ok:
                break
            if all(abs(new[cx].get(t, 0.0) - late[cx].get(t, 0.0)) < 1e-6 for cx in order for t in set(new[cx]) | set(late[cx])):
                published = {cx: {tid: base[cx][tid] + eff[cx][tid] for tid in base[cx] if abs(eff[cx][tid]) > 1e-6}
                             for cx in order}
                return res, published
            late = new
        return None

    def _observed(self, n, av, allf, cx):
        R = self.D.R
        out = set()
        for tid in R["state"][n]:
            if visible_passage(R, tid, cx, av) is not None:
                out.add(tid)
                continue
            dn = (R["meta"].get(tid) or {}).get("direction")
            trg = cw3gate.TRIGGER.get((cx, dn))
            if trg and any(fa <= av for fa, x in R["stamps"].get((tid,) + trg) or []):
                out.add(tid)
        return out

    def _crossing(self, n, av, allf, cx, late, locked, allow_hold):
        """Gate windows at one crossing. `late` = {tid: s} delay applied to passage, trigger and clearance of trains
        not in `locked` (trains with an observed passage/trigger here or further along their way).
        Returns (windows, held passage by tid, undelayed passage by tid)."""
        D, R = self.D, self.D.R
        ps, clear, sig, start, base = [], {}, {}, {}, {}
        for tid in R["state"][n]:
            vp = visible_passage(R, tid, cx, av)
            fc = allf.get(tid, ({}, None))[0]
            if vp is not None:
                t = vp
                sig[tid] = 5.0
            elif ("cx", cx) in fc:
                t = fc[("cx", cx)][0]
                sig[tid] = max(5.0, (fc[("cx", cx)][2] - fc[("cx", cx)][1]) / 2.56)
            else:
                continue
            if t < av - 900 or t > av + 3600:
                continue
            base[tid] = t
            dl = 0.0 if vp is not None else late.get(tid, 0.0)   # locked trains only ever get progression shifts
            t0 = t
            t += dl
            ps.append((t, tid))
            dn = (R["meta"].get(tid) or {}).get("direction")
            trg = cw3gate.TRIGGER.get((cx, dn))
            if trg:
                v = R["stamps"].get((tid,) + trg)
                te = None
                for fa, x in v or []:
                    if fa <= av:
                        te = x
                if te is not None:           # observed trigger: the closing is fixed by evidence, never shifted
                    st0 = cw3gate.trigger_start(cx, dn, te, t0, self.over)
                else:
                    te = fc[trg][0] + dl if trg in fc else None
                    st0 = cw3gate.trigger_start(cx, dn, te, t, self.over)
                if st0 is not None:
                    start[tid] = st0
            if cx == "lansdowne" and not tid.startswith("E") and (R["meta"].get(tid) or {}).get("direction") == "S":
                v = R["stamps"].get((tid, "LDWNE", "A"))
                a = None
                for fa, x in v or []:
                    if fa <= av:
                        a = x
                if a is None:
                    f2, _ = D.train_forecast(n, tid, targets=[("LDWNE", "A")])
                    a = f2.get(("LDWNE", "A"), [None])[0]
                    if a:
                        a += dl
                if a:
                    clear[tid] = a + cw3gate.LONG_S_LANSDOWNE
        if self.enforce_cycles:
            directions = {tid: (R["meta"].get(tid) or {}).get("direction") for _, tid in ps}
            hp = {}
            w = cw3gate.live_windows(ps, cx, directions, self.over, clear=clear, sigma=sig, theta=self.theta,
                                     start=start, confirmed=locked, held_passage=hp, allow_hold=allow_hold)
            return w, hp, base
        return cw3gate.windows(ps, cx, self.over, clear=clear, sigma=sig, theta=self.theta, start=start), {}, base
