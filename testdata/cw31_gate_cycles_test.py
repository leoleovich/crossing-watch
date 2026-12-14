import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'internal', 'cw31', 'runtime'))
from cw3gate import live_windows


class GateCycles(unittest.TestCase):
    def fit(self, p, s, ds, **kwargs):
        return live_windows(p, 'test', ds, start=s, **kwargs)

    def test_touching_legacy_split_not_three_train_closure(self):
        p = [(160, 'local-a'), (214, 'local-b'), (390, 'local-c')]
        s = {'local-a': 10, 'local-b': 60, 'local-c': 239}
        ds = {'local-a': 'S', 'local-b': 'N', 'local-c': 'S'}
        self.assertEqual(self.fit(p, s, ds, theta=.6), [(10, 415, list(ds), True)])

    def test_eligible_opposing_pair_is_one_cycle(self):
        self.assertEqual(self.fit([(140, 'a'), (180, 'b')], {'a': 0, 'b': 45}, {'a': 'N', 'b': 'S'}),
                         [(0, 205, ['a', 'b'], False)])

    def test_best_guess_for_marginal_opposing_hold(self):
        ds = {'a': 'N', 'b': 'S'}
        p = [(140, 'a'), (300, 'b')]
        for amber, unavailable in ((164, False), (165, False), (166, True), (184, True), (185, False)):
            with self.subTest(amber=amber):
                want = [(0, 325, ['a', 'b'], unavailable)] if amber < 185 else [
                    (0, 165, ['a'], False), (185, 325, ['b'], False)]
                self.assertEqual(self.fit(p, {'a': 0, 'b': amber}, ds, theta=.6), want)

    def test_overlap_fallback_does_not_override_long_hold(self):
        self.assertEqual(self.fit([(230, 'a'), (330, 'b')], {'a': 0, 'b': 245},
                                  {'a': 'N', 'b': 'S'}, theta=.6),
                         [(0, 355, ['a', 'b'], True)])

    def test_overlap_fallback_uses_clearance_not_passage(self):
        self.assertEqual(self.fit([(140, 'a'), (300, 'b')], {'a': 0, 'b': 175},
                                  {'a': 'N', 'b': 'S'}, theta=.6, clear={'a': 150}),
                         [(0, 325, ['a', 'b'], False)])

    def test_same_direction_and_unknown_class_do_not_merge(self):
        for other in ('N', None):
            with self.subTest(other=other):
                self.assertEqual(self.fit([(140, 'a'), (180, 'b')], {'a': 0, 'b': 45}, {'a': 'N', 'b': other}),
                                 [(0, 205, ['a', 'b'], True)])

    def test_boundary_and_preserved_ids(self):
        for gap in (0, 19, 20, 21):
            with self.subTest(gap=gap):
                p = [(140, 'a'), (300, 'b')]
                s = {'a': 0, 'b': 165+gap}
                expect = [(0, 325, ['a', 'b'], True)] if gap < 20 else [
                    (0, 165, ['a'], False), (165+gap, 325, ['b'], False)]
                self.assertEqual(self.fit(p, s, {'a': 'N', 'b': 'N'}), expect)

    def test_plausible_third_kept_in_real_later_cycle(self):
        p = [(140, 'a'), (180, 'b'), (370, 'c')]
        s = {'a': 0, 'b': 45, 'c': 225}
        self.assertEqual(self.fit(p, s, {'a': 'N', 'b': 'S', 'c': 'N'}),
                         [(0, 205, ['a', 'b'], False), (225, 395, ['c'], False)])

    def test_last_clear_is_not_the_passage(self):
        p = [(140, 'a'), (300, 'b')]
        s = {'a': 0, 'b': 185}
        self.assertEqual(self.fit(p, s, {'a': 'N', 'b': 'N'}, clear={'a': 160}),
                         [(0, 325, ['a', 'b'], True)])


if __name__ == '__main__':
    unittest.main()
