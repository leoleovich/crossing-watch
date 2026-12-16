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


MIN_OPEN = 20.0   # FOI 212: at least 20 s of fully open road before the next closure once a reopening occurs


def live_windows(passages, cx, directions, over=None, clear=None, sigma=None, theta=0.5, start=None,
                 confirmed=(), held_passage=None, allow_hold=True):
    """Fit road cycles that satisfy CW-02/03/05 and predict them, rather than withholding the road state.

    Cycles are built in order of first amber (trigger + offset, else passage - lead). A cycle opened by
    train A may take ONE partner: the earliest later train of the opposite direction whose amber overlaps
    A's closure (by more than the crossing gap, with probability >= theta), provided A clears before the
    long-hold limit tmax. A same-direction train never joins (CW-02); it waits for the next cycle, so an
    opposing train behind it can still share A's closure. No cycle has three trains.
    The next cycle's first amber is no earlier than 20 s after the previous cycle is fully open (CW-03). A
    train whose own amber would come sooner is treated as held at its protecting signal (queue timing,
    CW-05): amber at open + reopen (cw3.1 frozen 30 s, never below 20 s) and passage no earlier than
    amber + reclose_lead. Every train ID is kept.
    A train without a known direction is never paired (it cannot be shown to be the opposing service).
    A hold that moves the passage is written to held_passage[tid] so the published train ETA moves with the
    barrier (CW-08). A train whose passage or trigger is already observed cannot be held: the conflict means the previous
    cycle's end is wrong, so that cycle and the train become one unsupported span (CW-05, never asserted open).
    allow_hold=False resolves every such conflict as an unsupported span (fallback; no train is delayed).
    Returns [(start, end, [tids], unsupported)].
    (cw3.1's forecaster only emits trains whose direction is N or S.)
    """
    p = par(cx, over)
    clear, sigma, start = clear or {}, sigma or {}, start or {}
    held_passage = {} if held_passage is None else held_passage
    confirmed = set(confirmed)
    rem, passage = [], {}
    for t, tid in passages:
        tc = max(t, clear.get(tid, t))
        passage[tid] = t
        rem.append([start.get(tid, t - p["lead"]), tc, tid])
    rem.sort()
    out, prev_end = [], None
    while rem:
        s, tc, tid = rem.pop(0)
        if prev_end is not None and s < prev_end + MIN_OPEN:
            if tid in confirmed or not allow_hold:
                a0, e0, ids0, _ = out.pop()
                prev_end = max(e0, tc + p["release"])
                out.append((a0, prev_end, ids0 + [tid], True))
                continue
            s = prev_end + max(MIN_OPEN, p["reopen"])   # queue reopening (cw3.1 frozen value)
            shift = s + p["reclose_lead"] - passage[tid]   # the train itself passes >= reclose_lead after amber
            if shift > 0:
                held_passage[tid] = passage[tid] + shift
                tc += shift
        e = tc + p["release"]
        ids, sg = [tid], sigma.get(tid, 5.0)
        unsupported = False
        if directions.get(tid) in ("N", "S") and tc - s < p["tmax"]:
            for j, (s2, tc2, tid2) in enumerate(rem):
                if s2 > e + 3 * math.hypot(sg, sigma.get(tid2, 5.0)) + abs(p["gap"]):
                    break
                if directions.get(tid2) not in ("N", "S"):
                    continue
                if directions.get(tid2) == directions.get(tid):
                    continue
                sd = math.hypot(sg, sigma.get(tid2, 5.0))
                p_join = _phi((e + p["gap"] - s2) / sd) if sd > 0 else float(s2 < e + p["gap"])
                if p_join >= theta:
                    shift = s + p["reclose_lead"] - passage[tid2]
                    if shift > 0:
                        # the partner's own amber came during the enforced opening: it is held too (CW-08)
                        if tid2 in confirmed or not allow_hold:
                            break   # an observed passage cannot be delayed; it gets its own (unresolved) cycle
                        held_passage[tid2] = passage[tid2] + shift
                        tc2 += shift
                    rem.pop(j)
                    ids.append(tid2)
                    e = max(e, tc2 + p["release"])
                break
        out.append((s, e, ids, unsupported))
        prev_end = e
    return out
