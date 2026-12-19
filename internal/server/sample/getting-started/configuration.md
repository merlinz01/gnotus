The planner reads its settings from `planner.toml`, in the data folder.

## Climate

```toml
[climate]
# The average dates of the last spring frost and first autumn frost
last_frost = "04-20"
first_frost = "10-15"
hardiness_zone = "7b"
```

## Settings

| Setting | Default | Description |
| --- | --- | --- |
| `units` | `metric` | `metric` or `imperial` |
| `week_starts` | `monday` | The first day of the week in the calendar |
| `forecast` | `true` | Get weather forecasts, to warn about frost |
| `reminders` | `email` | How to send reminders: `email`, `push` or `none` |

## Beds

Each bed has a name, a size and the hours of sun it gets:

```toml
[[beds]]
name = "Raised bed 1"
width = 1.2
length = 2.4
sun_hours = 8
```

See the [FAQ](/getting-started/faq) if the planner says a bed is too shady.
