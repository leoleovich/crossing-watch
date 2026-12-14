# Crossing Watch contributor instructions

Read [the crossing forecast design](docs/crossing-forecast-design.md) before changing train timing, closure grouping, the API, or the timeline UI. Its CW-* requirements apply to all forecasting strategies, including fallback. The implementation and legacy heuristics are not the source of truth for these requirements.

Never merge two cycles solely because their rounded timestamps touch; never convert a forecast inconsistency, expired ETA or missing feed into an open-road claim. A normal closure allows one train each way, and a distinct reopening must have at least 20 seconds of fully open road. See the design for the bounded long-distance exception, phase definitions and required tests.

For behaviour changes, name the affected CW-* requirements, add an automated regression for the failure, and replay the relevant witnessed cases with as-issued forecasts. Do not tune on a held-out day, infer gate truth from station times, publish private captures, or deploy an unverified change. The app estimates road delays and never grants clearance to cross.
