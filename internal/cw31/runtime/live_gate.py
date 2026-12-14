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

    def at(self, n):
        if n in self.cache:
            return self.cache[n]
        D, R = self.D, self.D.R
        av = R["av"][n]
        allf = D.issue_forecast(n, head_scale=self.head_scale)
        res = {}
        for cx in CX:
            ps, clear, sig, start = [], {}, {}, {}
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
                ps.append((t, tid))
                dn = (R["meta"].get(tid) or {}).get("direction")
                trg = cw3gate.TRIGGER.get((cx, dn))
                if trg:
                    v = R["stamps"].get((tid,) + trg)
                    te = None
                    for fa, x in v or []:
                        if fa <= av:
                            te = x
                    if te is None and trg in fc:
                        te = fc[trg][0]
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
                        clear[tid] = a + cw3gate.LONG_S_LANSDOWNE
            if self.enforce_cycles:
                directions = {tid: (R["meta"].get(tid) or {}).get("direction") for _, tid in ps}
                res[cx] = cw3gate.live_windows(ps, cx, directions, self.over, clear=clear,
                                               sigma=sig, theta=self.theta, start=start)
            else:
                res[cx] = cw3gate.windows(ps, cx, self.over, clear=clear, sigma=sig, theta=self.theta, start=start)
        self.cache[n] = res
        return res
