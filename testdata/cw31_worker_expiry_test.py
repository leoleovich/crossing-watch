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

if __name__ == '__main__':
    unittest.main()
