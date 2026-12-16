import pathlib
import sys
from types import SimpleNamespace
import unittest
from unittest.mock import patch

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1] / 'internal/cw31/runtime'))
import worker


class WorkerExpiry(unittest.TestCase):
    def test_subsecond_expiry_preserves_other_windows(self):
        epoch = 1800000000
        train = dict(id='local-a', code='local', direction='N', kind='DART')
        for offset in (0, 3600):
            with self.subTest(offset=offset):
                n = epoch + offset
                svc = worker.Service.__new__(worker.Service)
                svc.offset, svc.over, svc.theta = offset, None, .5
                svc.day = worker.datetime.fromtimestamp(n, worker.timezone.utc).date().isoformat()
                svc.R = {
                    'issues': [], 'av': {}, 'state': {}, 'plan': {}, 'boards': {},
                    'kind': {}, 'sched': {}, 'stamps': {}, 'meta': {},
                }
                class Model:
                    def issue_forecast(self, issue):
                        return {}
                svc.D = Model()
                svc.D.routes, svc.D.F = {}, SimpleNamespace()
                raw = {
                    'lansdowne': [(n-30, n+.5, ['local-a'], False)],
                    'serpentine': [(n-30, n+.51, ['local-a'], False)],
                    'merrion': [(n+60, n+90, ['local-a'], False)],
                }
                with patch.object(worker, 'SameDay'), patch.object(worker, 'visible_passage', return_value=n), \
                     patch.object(worker, 'GateForecaster', return_value=SimpleNamespace(at=lambda _: raw)):
                    response = svc.update(dict(epoch=epoch, utcOffset=offset, available=True, trains=[train]))
                self.assertTrue(response['available'])
                self.assertEqual(response['windows']['lansdowne'], [])
                self.assertEqual(response['windows']['serpentine'][0]['end'], epoch+1)
                self.assertEqual(response['windows']['merrion'][0]['start'], epoch+60)

    def test_held_follower_eta_matches_its_cycle(self):
        epoch = 1800000000
        trains = [dict(id='local-a', code='local', direction='N', kind='DART'),
                  dict(id='local-b', code='local', direction='N', kind='DART')]
        svc = worker.Service.__new__(worker.Service)
        svc.offset, svc.over, svc.theta = 0, None, .5
        svc.day = worker.datetime.fromtimestamp(epoch, worker.timezone.utc).date().isoformat()
        svc.R = {'issues': [], 'av': {}, 'state': {}, 'plan': {}, 'boards': {},
                 'kind': {}, 'sched': {}, 'stamps': {}, 'meta': {}}
        n = epoch
        fc = {'local-a': ({('cx', 'lansdowne'): (n+140, n+135, n+145)}, None),
              'local-b': ({('cx', 'lansdowne'): (n+180, n+175, n+185)}, None)}
        class Model:
            def issue_forecast(self, issue):
                return fc
        svc.D = Model()
        svc.D.routes, svc.D.F = {}, SimpleNamespace()
        raw = {'lansdowne': [(n, n+165, ['local-a'], False), (n+185, n+260, ['local-b'], False)]}
        gf = SimpleNamespace(at=lambda _: raw, held={n: {'lansdowne': {'local-b': n+235}}})
        with patch.object(worker, 'SameDay'), patch.object(worker, 'visible_passage', return_value=None), \
             patch.object(worker, 'GateForecaster', return_value=gf):
            response = svc.update(dict(epoch=epoch, utcOffset=0, available=True, trains=trains))
        w = response['windows']['lansdowne'][1]
        self.assertEqual(w['trains'][0]['eta'], epoch+235)
        self.assertTrue(w['start'] < w['trains'][0]['eta'] < w['end'])

if __name__ == '__main__':
    unittest.main()
