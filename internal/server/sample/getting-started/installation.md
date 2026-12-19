## Requirements

- A computer running Linux, macOS or Windows
- 200 MB of free disk space
- An internet connection for weather forecasts (optional)

## Installing on a computer

Download the latest release for your system and run the installer.
The planner starts with an example garden, which you can delete.

## Installing on a server

To share a garden with your household, run the planner as a server:

```sh
docker run -d --name planner \
  -p 8080:8080 \
  -v planner-data:/data \
  registry.example.com/larkspur/planner:latest
```

Then open <http://localhost:8080> in a browser.

> **Tip:** back up the `planner-data` volume before upgrading.

## Upgrading

1. Stop the planner.
2. Back up your data.
3. Install the new version over the old one.
4. Start the planner. Your gardens are upgraded the first time it runs.
