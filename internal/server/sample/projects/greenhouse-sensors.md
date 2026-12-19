Small sensors that report the temperature and humidity in a greenhouse,
so the planner can warn about frost and overheating.

## Status

Paused until January. The test sensors' batteries last about 3 weeks,
and we want at least 6 months.

## How a sensor reports

Each sensor sends a reading every 5 minutes:

```json
{
  "sensor": "greenhouse-1",
  "temperature": 4.5,
  "humidity": 82,
  "battery": 3.61
}
```

The planner warns when the temperature drops below 2 °C:

```python
def check(reading, threshold=2.0):
    if reading["temperature"] < threshold:
        warn(f"Frost risk in {reading['sensor']}: {reading['temperature']} °C")
```

## Ideas for the battery problem

1. Send readings every 15 minutes instead of 5
2. Turn the radio off between readings
3. Use a bigger battery, with a small solar panel
