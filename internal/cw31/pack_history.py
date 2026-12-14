"""Pack a user-supplied archive of public Irish Rail getTrainMovementsXML files.
Usage: python3 internal/cw31/pack_history.py API-RAW.tar.xz 2026-12-13 history.xz
No network, witness data, app captures, or private access is used.
"""
import json
import lzma
import pathlib
import sys
import tarfile
from collections import Counter
from datetime import datetime

sys.path.insert(0, str(pathlib.Path(__file__).parent / "runtime"))
from cw3hist import parse

source, cutoff, output = sys.argv[1:]
data, names, count = {}, {}, Counter()
with tarfile.open(source, "r:xz") as ar:
    for m in ar:
        if not m.isfile() or not m.name.endswith(".xml"):
            continue
        day = pathlib.PurePosixPath(m.name).parent.name
        if day >= cutoff:
            continue
        z = int(datetime.fromisoformat(day + "T00:00:00+00:00").timestamp())
        count[day] += 1
        t = parse(ar.extractfile(m).read().decode("utf-8", "replace"), day, names)
        if not t or not t["dn"] or not all(s["code"] for s in t["stops"]) or not any(s["a"] or s["d"] for s in t["stops"]):
            continue
        spec = [t["code"], t["dn"], t["origin"], [[s["code"], s["sa"]-z if s["sa"] else 0, s["sd"]-z if s["sd"] else 0] for s in t["stops"]]]
        observed = []
        for s in t["stops"]:
            ref = s["sa"] or s["sd"] or z
            observed.extend((s["a"]-ref if s["a"] else None, s["d"]-ref if s["d"] else None))
        data.setdefault(day, {})[t["code"]] = (spec, observed)

templates, lookup, days = [], {}, {}
for day, trips in sorted(data.items()):
    if count[day] < 470:
        continue
    days[day] = []
    for _, (spec, observed) in sorted(trips.items()):
        key = json.dumps(spec, separators=(",", ":"))
        if key not in lookup:
            lookup[key] = len(templates)
            templates.append(spec)
        days[day].append([lookup[key], observed])
if len(days) < 26:
    raise SystemExit("too few complete service dates")
payload = json.dumps({"days":days, "names":names, "templates":templates}, separators=(",",":"), sort_keys=True).encode()
pathlib.Path(output).write_bytes(lzma.compress(payload, preset=6))
