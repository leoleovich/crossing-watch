"""Gate-cycle regressions for the design's required cases (docs/crossing-forecast-design.md, CW-02/03/05).
Synthetic train IDs and elapsed seconds only; no field data. Test crossing 'test' uses the default parameters:
lead 145 s, release 25 s, join if the next amber overlaps the closure by more than 5 s, long hold 230 s,
held train passes >= 50 s after its amber."""
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'internal', 'cw31', 'runtime'))
from cw3gate import live_windows


def gaps(cycles):
    return [b[0] - a[1] for a, b in zip(cycles, cycles[1:])]


class GateCycles(unittest.TestCase):
    def fit(self, p, s, ds, **kw):
        return live_windows(p, 'test', ds, start=s, theta=.6, **kw)

    def check_contract(self, cycles, ds):
        ids = [t for c in cycles for t in c[2]]
        self.assertEqual(len(ids), len(set(ids)))                       # every train once
        for c in cycles:
            self.assertLessEqual(len(c[2]), 2)                          # CW-02: no three-train cycle
            if len(c[2]) == 2:
                self.assertEqual({ds[c[2][0]], ds[c[2][1]]}, {'N', 'S'})  # CW-02: one each way
            self.assertFalse(c[3])                                     # resolved, not withheld
        for g in gaps(cycles):
            self.assertGreaterEqual(g, 20)                              # CW-03: a reopening is >= 20 s

    def test_one_dart(self):
        self.assertEqual(self.fit([(140, 'a')], {'a': 0}, {'a': 'N'}), [(0, 165, ['a'], False)])

    def test_continuous_opposing_pair(self):
        out = self.fit([(140, 'a'), (180, 'b')], {'a': 0, 'b': 45}, {'a': 'N', 'b': 'S'})
        self.assertEqual(out, [(0, 205, ['a', 'b'], False)])

    def test_opposing_pair_with_genuine_short_opening(self):
        # b's amber 23 s after a is fully open: a real 23 s reopening, not padded or joined
        out = self.fit([(140, 'a'), (300, 'b')], {'a': 0, 'b': 188}, {'a': 'N', 'b': 'S'})
        self.assertEqual(out, [(0, 165, ['a'], False), (188, 325, ['b'], False)])

    def test_open_window_boundaries_19_20_21(self):
        # opposing pair whose next amber comes 19/20/21 s after the opening: the opening is real (no overlap),
        # and it is never shorter than 20 s; at 19 s the second train's amber is held to +20 s
        for g in (19, 20, 21):
            with self.subTest(gap=g):
                out = self.fit([(140, 'a'), (300, 'b')], {'a': 0, 'b': 165 + g}, {'a': 'N', 'b': 'S'})
                self.assertEqual(out[0], (0, 165, ['a'], False))
                self.assertEqual(out[1][0], 165 + (g if g >= 20 else 30))   # held: queue reopening
                self.check_contract(out, {'a': 'N', 'b': 'S'})

    def test_same_direction_queue_never_merges(self):
        for amber in (45, 165, 175, 200):
            with self.subTest(amber=amber):
                ds = {'a': 'N', 'b': 'N'}
                out = self.fit([(140, 'a'), (300, 'b')], {'a': 0, 'b': amber}, ds)
                self.assertEqual([c[2] for c in out], [['a'], ['b']])
                self.check_contract(out, ds)

    def test_three_darts_keep_ids_and_no_three_train_cycle(self):
        p = [(160, 'a'), (214, 'b'), (390, 'c')]
        s = {'a': 10, 'b': 60, 'c': 239}
        ds = {'a': 'S', 'b': 'N', 'c': 'S'}
        out = self.fit(p, s, ds)
        self.assertEqual([c[2] for c in out], [['a', 'b'], ['c']])
        self.check_contract(out, ds)

    def test_queued_same_direction_does_not_block_opposing_partner(self):
        # a (S) then a queued S follower whose amber precedes the opposing N train: a+N share, S waits
        p = [(180, 'a'), (330, 'q'), (300, 'n')]
        s = {'a': 0, 'q': 150, 'n': 170}
        ds = {'a': 'S', 'q': 'S', 'n': 'N'}
        out = self.fit(p, s, ds)
        self.assertEqual([c[2] for c in out], [['a', 'n'], ['q']])
        self.check_contract(out, ds)

    def test_long_hold_reopens(self):
        # a closure already >= 230 s old when its first train clears does not take a partner (forced reopening)
        out = self.fit([(240, 'a'), (330, 'b')], {'a': 0, 'b': 200}, {'a': 'N', 'b': 'S'})
        self.assertEqual([c[2] for c in out], [['a'], ['b']])
        self.check_contract(out, {'a': 'N', 'b': 'S'})

    def test_clipped_cycle_regression(self):
        # design: cycle A (S+N) ends +240 s; a second S whose unconstrained start overlaps A is NOT a third
        # member; it gets a separate cycle after a >= 20 s opening, all three IDs kept
        p = [(150, 's1'), (215, 'n1'), (300, 's2')]
        s = {'s1': 5, 'n1': 70, 's2': 230}
        ds = {'s1': 'S', 'n1': 'N', 's2': 'S'}
        out = self.fit(p, s, ds)
        self.assertEqual([c[2] for c in out], [['s1', 'n1'], ['s2']])
        self.assertEqual(out[0][1], 240)
        self.check_contract(out, ds)

    def test_clearance_not_passage_sets_opening(self):
        out = self.fit([(140, 'a'), (300, 'b')], {'a': 0, 'b': 160}, {'a': 'N', 'b': 'S'}, clear={'a': 150})
        self.assertEqual(out, [(0, 325, ['a', 'b'], False)])

    def test_unknown_direction_is_never_paired(self):
        out = self.fit([(140, 'a'), (180, 'b')], {'a': 0, 'b': 45}, {'a': 'N', 'b': None})
        self.assertEqual([c[2] for c in out], [['a'], ['b']])
        self.assertGreaterEqual(gaps(out)[0], 20)

    def test_hold_moves_train_eta_with_barrier(self):
        # reviewer case: a follower forecast to pass at 180 s cannot have its amber after its own passage
        held = {}
        out = live_windows([(140, 'a'), (180, 'b')], 'test', {'a': 'N', 'b': 'N'},
                           start={'a': 0, 'b': 45}, held_passage=held)
        self.assertEqual([c[2] for c in out], [['a'], ['b']])
        self.assertIn('b', held)
        self.assertGreaterEqual(held['b'] - out[1][0], 50)       # passage >= amber + reclose_lead
        self.assertLess(held['b'], out[1][1])                    # and inside its own cycle
        self.check_contract(out, {'a': 'N', 'b': 'N'})

    def test_hold_that_only_moves_amber_keeps_eta(self):
        held = {}
        live_windows([(140, 'a'), (300, 'b')], 'test', {'a': 'N', 'b': 'N'},
                     start={'a': 0, 'b': 175}, held_passage=held)
        self.assertEqual(held, {})

    def test_confirmed_train_is_never_held(self):
        # an observed passage cannot be delayed: the conflict is unresolved, never shown as an opening
        held = {}
        out = live_windows([(140, 'a'), (180, 'b')], 'test', {'a': 'N', 'b': 'N'},
                           start={'a': 0, 'b': 45}, confirmed={'b'}, held_passage=held)
        self.assertEqual(out, [(0, 205, ['a', 'b'], True)])
        self.assertEqual(held, {})

    def test_partner_of_held_cycle_is_held_too(self):
        # a follower held after a long cycle; the opposing train joining the held cycle is held too
        held = {}
        ds = {'a': 'S', 'b': 'N', 'c': 'S'}
        out = live_windows([(140, 'a'), (200, 'b'), (180, 'c')], 'test', ds,
                           start={'a': 0, 'b': 170, 'c': 45}, held_passage=held)
        self.check_contract(out, ds)
        for st, en, ids, _ in out[1:]:
            for tid in ids:
                eta = held.get(tid, {'a': 140, 'b': 200, 'c': 180}[tid])
                self.assertGreaterEqual(eta - st, 50, tid)
                self.assertLess(eta, en, tid)

    def test_hold_uses_train_passage_not_long_train_clearance(self):
        # long train: clearance 45 s after passage must not hide a passage only 20 s after the held amber
        held = {}
        out = live_windows([(140, 'a'), (205, 'b')], 'test', {'a': 'S', 'b': 'S'},
                           start={'a': 0, 'b': 60}, clear={'b': 250}, held_passage=held)
        self.assertGreaterEqual(held['b'] - out[1][0], 50)
        self.assertGreaterEqual(out[1][1], 250 + (held['b'] - 205))


if __name__ == '__main__':
    unittest.main()
