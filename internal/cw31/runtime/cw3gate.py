"""Barrier windows from (predicted or actual) station-derived train passages.

Per train: closing = passage - LEAD, opening = passage + RELEASE (per crossing; witness-calibrated, see cw3witness).
Trains share one closure when the next closing comes before the current opening + GAP.
Forced reopening: if a train passes when the closure has already lasted >= TMAX, the barrier opens for REOPEN s
even though the next train would otherwise join (Lansdowne 28/30/33 s witnessed reopenings).
"""

DEFAULT = dict(lead=145.0, release=25.0, gap=-5.0, tmax=230.0, reopen=30.0, reclose_lead=50.0, min_open=30.0)
# closing trigger: the barrier starts down at a train event + offset (witnessed: Serpentine S = Grand Canal Dock
# departure +14..21 s, Serpentine N = Sydney Parade departure +12..39 s, Lansdowne S = Grand Canal Dock arrival
# +4..22 s).  Elsewhere (no witnessed exact closings) closing = passage - lead.
TRIGGER = {("lansdowne", "S"): ("GCDK", "A"), ("serpentine", "S"): ("GCDK", "D"), ("serpentine", "N"): ("SIDNY", "D")}
MIN_LEAD, MAX_LEAD = 60.0, 420.0

PARAMS = {
    "lansdowne": dict(lead=143.1, release=22.8, trig_S=5.5),
    "serpentine": dict(lead=142.6, release=20.1, trig_S=18.2, trig_N=25.0),
}


def par(cx, over=None):
    p = dict(DEFAULT)
    p.update(PARAMS.get(cx, {}))
    if over:
        p.update(over.get(cx, over.get("*", {})))
    return p


import math


def _phi(x):
    return 0.5 * (1 + math.erf(x / math.sqrt(2)))


def trigger_start(cx, dn, t_event, passage, over=None):
    """closing time from a trigger event (or None if this crossing/direction has no trigger)"""
    if (cx, dn) not in TRIGGER or t_event is None:
        return None
    off = par(cx, over).get("trig_" + dn)
    if off is None:
        return None
    s = t_event + off
    return min(max(s, passage - MAX_LEAD), passage - MIN_LEAD)


def windows(passages, cx, over=None, clear=None, sigma=None, theta=0.5, start=None):
    """passages: [(t, tid)] station-derived passages; clear: optional {tid: gate-clear time} (long trains).
    -> [(start, end, [tids])] sorted, non-overlapping."""
    p = par(cx, over)
    clear = clear or {}
    sigma = sigma or {}
    start = start or {}
    ps = sorted(passages)
    out = []
    cur = None
    for t, tid in ps:
        tc = max(t, clear.get(tid, t))
        s, e = start.get(tid, t - p["lead"]), tc + p["release"]
        if cur is None:
            cur = [s, e, [tid], tc, sigma.get(tid, 5.0)]
            continue
        cs, ce, ids, last_t, sg = cur
        sd = math.sqrt(sg ** 2 + sigma.get(tid, 5.0) ** 2)
        pj = _phi((ce + p["gap"] - s) / sd) if sd > 0 else float(s < ce + p["gap"])
        if pj >= theta and s < ce + p["gap"] + 3 * sd:
            # would join: forced reopening if the closure has lasted >= tmax when its last train clears
            if last_t - cs >= p["tmax"]:
                end = last_t + p["release"]
                out.append((cs, end, ids))
                ns = max(s, end + p["reopen"])
                # the train cannot pass until the barrier is down again (witnessed re-close leads 77 s / 87 s)
                cur = [ns, max(e, ns + p["reclose_lead"] + p["release"]), [tid], max(tc, ns + p["reclose_lead"]),
                       sigma.get(tid, 5.0)]
            else:
                if e >= ce:
                    cur = [cs, e, ids + [tid], max(last_t, tc), sigma.get(tid, 5.0)]
                else:
                    cur = [cs, ce, ids + [tid], max(last_t, tc), sg]
        else:
            out.append((cs, ce, ids))
            # split under uncertainty: never overlap, never invent an opening (start no earlier than previous end).
            # (A 30 s minimum-open variant matched the witnessed 23-37 s reopenings but did not reduce total
            #  road-state error at +5 min on Dec 8-11, so it is off: use_min_open.)
            ns = max(s, ce)
            if p.get("use_min_open") and ns < ce + p["min_open"]:
                ns = ce + p["min_open"]
            cur = [ns, e if not p.get("use_min_open") else max(e, ns + p["reclose_lead"] + p["release"]), [tid],
                   tc, sigma.get(tid, 5.0)]
    if cur:
        out.append((cur[0], cur[1], cur[2]))
    return out


LONG_S_LANSDOWNE = 45.0   # non-DART southbound trains stop at Lansdowne with the rear still over the crossing


def gate_clear(R, labels, ldwne_arr=None):
    """{tid: gate-clear time} for trains whose rear stays over a crossing after the passage proxy."""
    out = {}
    for (tid, cx), t in labels.items():
        if cx != "lansdowne" or tid.startswith("E"):
            continue
        if (R["meta"].get(tid) or {}).get("direction") != "S":
            continue
        a = (ldwne_arr or {}).get(tid)
        if a is None:
            v = R["stamps"].get((tid, "LDWNE", "A"))
            a = v[-1][1] if v else None
        if a:
            out[tid] = a + LONG_S_LANSDOWNE
    return out


def live_windows(passages, cx, directions, over=None, clear=None, sigma=None, theta=0.5, start=None):
    """Fit road cycles without clipping a split or inventing a reopening.

    The fourth output field marks unsupported road state, not a closure.
    Such a span retains all the candidate trains. An unknown service class
    cannot establish a documented exception to the one-per-direction rule.
    """
    p = par(cx, over)
    clear, sigma, start = clear or {}, sigma or {}, start or {}
    candidates = []
    for t, tid in passages:
        tc = max(t, clear.get(tid, t))
        candidates.append((start.get(tid, t-p["lead"]), tc+p["release"], tid, tc))
    candidates.sort()
    by_id = {tid: (s, e, tc) for s, e, tid, tc in candidates}
    out, cur = [], None
    for s, e, tid, tc in candidates:
        if cur is None or s-cur[1] >= 20:
            if cur is not None:
                out.append((cur[0], cur[1], cur[2], cur[5]))
            cur = [s, e, [tid], tc, sigma.get(tid, 5.0), False]
            continue
        cs, ce, ids, last_clear, sg, unsupported = cur
        sd = math.hypot(sg, sigma.get(tid, 5.0))
        pj = _phi((ce + p["gap"] - s) / sd) if sd > 0 else float(s < ce + p["gap"])
        opposite = len(ids) == 1 and {directions.get(ids[0]), directions.get(tid)} == {"N", "S"}
        # A clipped boundary isn't a reopening. Nor is it evidence that an
        # ineligible group remains continuously closed. Don't move a train
        # or pad the gap to make otherwise incompatible timings fit.
        supported = not unsupported and opposite and pj >= theta and last_clear-cs < p["tmax"]
        cur = [cs, max(ce, e), ids+[tid], max(last_clear, tc),
               sigma.get(tid, 5.0) if e >= ce else sg, not supported]
    if cur is not None:
        out.append((cur[0], cur[1], cur[2], cur[5]))
    # A marginal two-train hold can still have a supported point estimate:
    # the next amber comes no later than the previous fully-open estimate.
    # This never adds a new gap or changes a boundary, and cannot salvage a
    # same-direction pair, a long hold, or a chain of three trains.
    fitted = []
    for s, e, ids, unsupported in out:
        if unsupported and len(ids) == 2 and {directions.get(k) for k in ids} == {"N", "S"}:
            first, second = sorted(ids, key=lambda k: (by_id[k][0], k))
            s1, e1, clear1 = by_id[first]
            s2 = by_id[second][0]
            if s2 <= e1 and clear1 - s1 < p["tmax"]:
                unsupported = False
        fitted.append((s, e, ids, unsupported))
    return fitted
