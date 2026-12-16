import pathlib
import sys
import unittest
from types import SimpleNamespace

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1] / 'internal/cw31/runtime'))
import cw3gate
import live_gate
from cw3hist import CX


def forecaster(passages, stamps=None, triggers=None):
    """passages: {tid: (direction, {crossing: passage})}; triggers: {tid: {(code, event): t}} forecast events"""
    n = 1800000000
    R = {'av': {n: n}, 'state': {n: {tid: {} for tid in passages}},
         'meta': {tid: {'direction': d} for tid, (d, _) in passages.items()}, 'stamps': stamps or {}}
    fc = {}
    for tid, (d, ps) in passages.items():
        f = {('cx', cx): (n + t, n + t - 5, n + t + 5) for cx, t in ps.items()}
        f.update({k: (n + t, n + t - 5, n + t + 5) for k, t in (triggers or {}).get(tid, {}).items()})
        fc[tid] = (f, None)
    D = SimpleNamespace(R=R, issue_forecast=lambda issue, **kw: fc,
                        train_forecast=lambda *a, **kw: ({}, None))
    live_gate._COR.clear()
    return n, live_gate.GateForecaster(D, over=None, theta=.6, enforce_cycles=True)


class LiveGate(unittest.TestCase):
    def test_hold_delays_same_train_at_downstream_crossings(self):
        # CW-05 whole interacting set: a southbound follower held at Lansdowne is as late at every later crossing
        ps = {'E1|d': ('S', {cx: 300 + 40 * i for i, cx in enumerate(sorted(CX, key=CX.get))}),
              'E2|d': ('S', {cx: 340 + 40 * i for i, cx in enumerate(sorted(CX, key=CX.get))})}
        n, g = forecaster(ps)
        g.at(n)
        held = g.held[n]
        self.assertIn('E2|d', held['lansdowne'])
        d = held['lansdowne']['E2|d'] - (n + 340)
        self.assertGreater(d, 0)
        for i, cx in enumerate(sorted(CX, key=CX.get)[1:], start=1):
            self.assertGreaterEqual(held[cx]['E2|d'], n + 340 + 40 * i + d - 1e-6, cx)
        for cx, ws in g.at(n).items():
            for s, e, ids, un in ws:
                for tid in ids:
                    if not un and tid in held[cx]:
                        self.assertTrue(s + 50 <= held[cx][tid] < e, (cx, tid))

    def test_observed_trigger_is_never_delayed(self):
        # E1 passes Lansdowne at +30 s; E2 is observed arriving at Grand Canal Dock (the Lansdowne S trigger), so
        # its closing is known and falls inside E1's closure. It cannot be held: one unresolved span, never open.
        trg = cw3gate.TRIGGER[('lansdowne', 'S')]
        ps = {'E1|d': ('S', {'lansdowne': 30}), 'E2|d': ('S', {'lansdowne': 60})}
        n0 = 1800000000
        n, g = forecaster(ps, stamps={('E2|d',) + trg: [(n0 - 5, n0 - 10)]})
        ws = g.at(n)['lansdowne']
        self.assertEqual(g.held[n]['lansdowne'], {})
        self.assertEqual(len(ws), 1)
        self.assertTrue(ws[0][3])
        self.assertEqual(sorted(ws[0][2]), ['E1|d', 'E2|d'])
    def test_downstream_observed_trigger_closing_never_moves(self):
        # northbound X would be held at Sandymount behind Y, but X's Serpentine trigger (Sydney Parade departure)
        # is already observed: X cannot be held anywhere up to Serpentine and its Serpentine closing stays fixed
        trg = cw3gate.TRIGGER[('serpentine', 'N')]
        n0 = 1800000000
        ps = {'Y|d': ('N', {'merrion': -150, 'sydney': -90, 'sandymount': 0, 'serpentine': 45, 'lansdowne': 90}),
              'X|d': ('N', {'merrion': -110, 'sydney': -50, 'sandymount': 40, 'serpentine': 85, 'lansdowne': 130})}
        n, g = forecaster(ps, stamps={('X|d',) + trg: [(n0 - 10, n0 - 15)]})
        res = g.at(n)
        for cx in ('merrion', 'sydney', 'sandymount', 'serpentine'):   # up to the observed event on its way north
            self.assertNotIn('X|d', g.held[n].get(cx, {}), cx)
        want = cw3gate.trigger_start('serpentine', 'N', n0 - 15, n0 + 85, None)
        for s, e, ids, un in res['serpentine']:
            if ids and ids[0] == 'X|d' and not un:
                self.assertAlmostEqual(s, want)

    def test_random_schedules_keep_route_order_and_spacing(self):
        # property test: tight same-direction spacing, holds never reorder trains, break route order or move ETAs
        import random
        from cw3hist import CX as _CX
        order = sorted(_CX, key=_CX.get)
        off = dict(lansdowne=0, serpentine=45, sandymount=100, sydney=200, merrion=290)
        rng = random.Random(7)
        for _ in range(150):
            ps, t = {}, {}
            for dn in ('S', 'N'):
                x, k = rng.uniform(-200, 200), 0
                while x < 1500:
                    o = off if dn == 'S' else {c: 290 - v for c, v in off.items()}
                    ps[f'{dn}{k}|d'] = (dn, {c: x + o[c] + rng.uniform(-8, 8) for c in order})
                    x += rng.uniform(140, 260); k += 1
            n, g = forecaster(ps)
            res = g.at(n)
            held = g.held[n]
            eta = {c: {tid: held.get(c, {}).get(tid, n + p[c]) for tid, (_, p) in ps.items()} for c in order}
            for tid, (dn, p) in ps.items():
                seq = order if dn == 'S' else order[::-1]
                for c0, c1 in zip(seq, seq[1:]):
                    self.assertGreaterEqual(eta[c1][tid] - eta[c0][tid], p[c1] - p[c0] - 1e-6)
            for c in order:
                for dn in ('N', 'S'):
                    ts = sorted((p[c], tid) for tid, (d, p) in ps.items() if d == dn)
                    for (b0, t0), (b1, t1) in zip(ts, ts[1:]):
                        self.assertGreaterEqual(eta[c][t1] - eta[c][t0], min(120, b1 - b0) - 1e-6)
                for s, e, ids, un in res[c]:
                    if not un:
                        for tid in ids:
                            self.assertTrue(s <= eta[c][tid] < e)

    def test_reversed_model_forecast_published_in_route_order(self):
        # CW-07 progression: the model forecasts Sydney Parade before Sandymount for a southbound train; the published
        # ETAs and closures follow the route, and a correct later forecast (Merrion) is not pushed back
        ps = {'E1|d': ('S', {'lansdowne': 300, 'serpentine': 345, 'sandymount': 400, 'sydney': 360, 'merrion': 600})}
        n, g = forecaster(ps)
        res = g.at(n)
        eta = {cx: g.held[n].get(cx, {}).get('E1|d', n + p) for cx, p in ps['E1|d'][1].items()}
        self.assertGreaterEqual(eta['sydney'], eta['sandymount'] + g._travel('sandymount', 'sydney') - 1e-6)
        self.assertAlmostEqual(eta['merrion'], n + 600)
        s, e, ids, un = res['sydney'][0]
        self.assertTrue(s <= eta['sydney'] < e)

    def test_fallback_without_holds_keeps_route_order(self):
        # if queue holds cannot settle, the forecast keeps progression and headway rules without holds
        ps = {'E1|d': ('S', {'lansdowne': 300, 'serpentine': 345, 'sandymount': 400, 'sydney': 360, 'merrion': 600})}
        n, g = forecaster(ps)
        settle = g._settle
        g._settle = lambda n_, av, allf, allow: None if allow else settle(n_, av, allf, allow)
        g.at(n)
        self.assertEqual(g.tier[n], 'no-holds')
        eta = {cx: g.held[n].get(cx, {}).get('E1|d', n + p) for cx, p in ps['E1|d'][1].items()}
        self.assertGreaterEqual(eta['sydney'], eta['sandymount'] + g._travel('sandymount', 'sydney') - 1e-6)

    def test_forecast_before_observed_crossing_is_pulled_into_route_order(self):
        # northbound: only the Serpentine trigger (Sydney Parade departure) is observed; the model forecasts Sandymount
        # 18 s after Serpentine. Sandymount is not observed, so it is pulled earlier; the observed Serpentine closing
        # and passage stay fixed
        trg = cw3gate.TRIGGER[('serpentine', 'N')]
        n0 = 1800000000
        ps = {'X|d': ('N', {'merrion': -200, 'sydney': -100, 'sandymount': 98, 'serpentine': 80, 'lansdowne': 130})}
        n, g = forecaster(ps, stamps={('X|d',) + trg: [(n0 - 10, n0 - 20)]})
        res = g.at(n)
        eta = {cx: g.held[n].get(cx, {}).get('X|d', n + p) for cx, p in ps['X|d'][1].items()}
        self.assertLessEqual(eta['sandymount'], eta['serpentine'] - g._travel('sandymount', 'serpentine') + 1e-6)
        self.assertAlmostEqual(eta['serpentine'], n + 80)
        want = cw3gate.trigger_start('serpentine', 'N', n0 - 20, n0 + 80, None)
        self.assertAlmostEqual(res['serpentine'][0][0], want)
        s, e, ids, un = res['sandymount'][0]
        self.assertTrue(s <= eta['sandymount'] < e)

    def test_both_triggers_observed_passage_pushed_closing_fixed(self):
        # southbound: Grand Canal Dock arrival and departure observed (Lansdowne and Serpentine triggers); the model
        # forecasts Serpentine before Lansdowne. The Serpentine passage is pushed into route order, its closing stays
        # where the observed departure puts it
        n0 = 1800000000
        stamps = {('X|d', 'GCDK', 'A'): [(n0 - 30, n0 - 40)], ('X|d', 'GCDK', 'D'): [(n0 - 5, n0 - 10)]}
        ps = {'X|d': ('S', {'lansdowne': 40, 'serpentine': 20, 'sandymount': 140, 'sydney': 230, 'merrion': 320})}
        n, g = forecaster(ps, stamps=stamps)
        res = g.at(n)
        eta = {cx: g.held[n].get(cx, {}).get('X|d', n + p) for cx, p in ps['X|d'][1].items()}
        self.assertGreaterEqual(eta['serpentine'], eta['lansdowne'] + g._travel('lansdowne', 'serpentine') - 1e-6)
        want = cw3gate.trigger_start('serpentine', 'S', n0 - 10, n0 + 20, None)
        s, e, ids, un = res['serpentine'][0]
        self.assertAlmostEqual(s, want)
        self.assertTrue(s <= eta['serpentine'] < e)

    def test_stale_observed_anchor_never_hides_an_approaching_train(self):
        # northbound X: Serpentine trigger observed but its forecast passage is already 50 s in the past (not confirmed);
        # Sandymount is due in 45 s. The pull must not move Sandymount into the past or drop its closure (CW-07)
        trg = cw3gate.TRIGGER[('serpentine', 'N')]
        n0 = 1800000000
        ps = {'X|d': ('N', {'merrion': -300, 'sydney': -200, 'sandymount': 45, 'serpentine': -50, 'lansdowne': 60})}
        n, g = forecaster(ps, stamps={('X|d',) + trg: [(n0 - 100, n0 - 110)]})
        res = g.at(n)
        eta = g.held[n].get('sandymount', {}).get('X|d', n + 45)
        self.assertGreaterEqual(eta, n)
        self.assertTrue(any('X|d' in ids and e > n for s, e, ids, un in res['sandymount']))


if __name__ == '__main__':
    unittest.main()
