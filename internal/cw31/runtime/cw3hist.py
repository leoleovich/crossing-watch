"""Irish Rail full-route movement history (public getTrainMovementsXML), normalized.

Sources searched in order (first hit per date wins): fresh-v2/api-raw/<date>/, api-data/raw/<date>/.
A date's directory is used only if it looks complete (>= 400 files) so the partial Dec 10 12:30 fetch is skipped.

hist(date) -> {tid: dict(code, date, dn, origin, dest, stops=[dict(code, order, type, sa, sd, a, d)])}
Direction: 'S' if the route visits PERSE before LDWNE, 'N' if after; None if it doesn't run through both.
Crossing passage from final stamps: passage(stops_by_code, dn, cx) (km interpolation, upstream D -> downstream A).
"""
import os, pickle, re
from datetime import datetime, timezone

HERE = os.path.dirname(os.path.abspath(__file__))
FRESH = os.path.dirname(HERE)
ROOTS = [os.path.join(FRESH, "api-raw")]
CACHE = os.path.join(FRESH, "cache")

ST = {"CNLLY": -1.241, "TARA": -0.633, "PERSE": 0.0, "GCDK": 0.820, "LDWNE": 1.663, "SMONT": 2.519,
      "SIDNY": 3.527, "BTSTN": 5.146, "BROCK": 6.502, "SEAPT": 7.495, "SHILL": 8.451, "DLERY": 9.684}
CX = {"lansdowne": 1.647, "serpentine": 2.141, "sandymount": 2.535, "sydney": 3.506, "merrion": 4.183}

REC = re.compile(r"<objTrainMovements>(.*?)</objTrainMovements>", re.S)
FLD = re.compile(r"<(\w+)>([^<]*)</\1>")
NAMES = {}  # full name -> code (filled while parsing)


def _epoch(day0, hms, ref=None):
    if not hms or hms == "00:00:00":
        return 0
    h, m, s = (int(x) for x in hms.split(":"))
    t = day0 + h * 3600 + m * 60 + s
    if ref and t < ref - 43200:
        t += 86400
    return t


def parse(txt, date, names=None):
    day0 = int(datetime.strptime(date, "%Y-%m-%d").replace(tzinfo=timezone.utc).timestamp())
    recs = [dict(FLD.findall(m.group(1))) for m in REC.finditer(txt)]
    if not recs:
        return None
    recs.sort(key=lambda f: int(f.get("LocationOrder") or 0))
    ref = None
    for f in recs:
        for k in ("ScheduledDeparture", "ScheduledArrival"):
            if f.get(k) and f[k] != "00:00:00":
                ref = _epoch(day0, f[k])
                break
        if ref:
            break
    stops = []
    for f in recs:
        code = f.get("LocationCode", "").strip()
        nm = (f.get("LocationFullName") or "").strip()
        if nm and code:
            NAMES[nm] = code
            if names is not None:
                names[nm] = code
        e = lambda k: _epoch(day0, f.get(k), ref)
        stops.append(dict(code=code, order=int(f.get("LocationOrder") or 0), type=f.get("LocationType", "").strip(),
                          sa=e("ScheduledArrival"), sd=e("ScheduledDeparture"), a=e("Arrival"), d=e("Departure"),
                          ea=e("ExpectedArrival"), ed=e("ExpectedDeparture")))
    codes = [s["code"] for s in stops]
    dn = None
    if "PERSE" in codes and "LDWNE" in codes:
        dn = "S" if codes.index("PERSE") < codes.index("LDWNE") else "N"
    elif "GCDK" in codes and "SMONT" in codes:
        dn = "S" if codes.index("GCDK") < codes.index("SMONT") else "N"
    return dict(code=recs[0].get("TrainCode", "").strip(), date=date, dn=dn,
                origin=(recs[0].get("TrainOrigin") or "").strip(), dest=(recs[0].get("TrainDestination") or "").strip(),
                stops=stops)


def _dir_for(date):
    for r in ROOTS:
        d = os.path.join(r, date)
        if os.path.isdir(d) and len([f for f in os.listdir(d) if f.endswith(".xml")]) >= 400 \
                and not os.path.exists(os.path.join(d, ".incomplete")):
            return d
    return None


_MEM = {}


def hist(date):
    if date in _MEM:
        return _MEM[date]
    _MEM[date] = _hist(date)
    return _MEM[date]


def _hist(date):
    cp = os.path.join(CACHE, f"hist-{date}.pkl")
    if os.path.exists(cp):
        D, names = pickle.load(open(cp, "rb"))
        NAMES.update(names)
        return D
    d = _dir_for(date)
    if not d:
        return {}
    tag = datetime.strptime(date, "%Y-%m-%d").strftime("%d %b %Y")
    D, own = {}, {}
    for fn in sorted(os.listdir(d)):
        if not fn.endswith(".xml"):
            continue
        r = parse(open(os.path.join(d, fn), encoding="utf-8", errors="replace").read(), date, own)
        if r and any(s["a"] or s["d"] for s in r["stops"]):
            D[f"{r['code']}|{tag}"] = r
    os.makedirs(CACHE, exist_ok=True)
    pickle.dump((D, own), open(cp, "wb"))
    return D


def bracket(dn, km, codes):
    seq = sorted((c for c in codes if c in ST), key=lambda c: ST[c], reverse=(dn == "N"))
    for a, b in zip(seq, seq[1:]):
        if min(ST[a], ST[b]) < km < max(ST[a], ST[b]):
            return a, b
    return None


def passage(by, dn, cx):
    """by: {code: (a, d)} final times. Returns interpolated crossing passage or None."""
    br = bracket(dn, CX[cx], [c for c, v in by.items() if v[0] or v[1]])
    if not br:
        return None
    a, b = br
    da = by[a][1] or by[a][0]
    ab = by[b][0] or by[b][1]
    if not da or not ab or ab < da or ab - da > 900:
        return None
    return da + (ab - da) * (CX[cx] - ST[a]) / (ST[b] - ST[a])


if __name__ == "__main__":
    import sys
    for date in sys.argv[1:]:
        D = hist(date)
        print(date, len(D), sum(1 for r in D.values() if r["dn"]))
