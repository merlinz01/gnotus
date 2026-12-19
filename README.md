<div align="center">

# ![logo](/icon.svg) Gnotus

Gnotus is an open-source, permissively licensed, and self-hosted knowledge-base software
for both public and internal documentation.

![License](https://img.shields.io/github/license/merlinz01/gnotus)
![Contributors](https://img.shields.io/github/contributors/merlinz01/gnotus)
![Repo Size](https://img.shields.io/github/repo-size/merlinz01/gnotus)
![Top Language](https://img.shields.io/github/languages/top/merlinz01/gnotus)

![CI Build](https://img.shields.io/github/actions/workflow/status/merlinz01/gnotus/build.yml?branch=main)
![GitHub Issues](https://img.shields.io/github/issues/merlinz01/gnotus)
![GitHub Closed Pull Requests](https://img.shields.io/github/issues-pr-closed/merlinz01/gnotus)
![Last Commit](https://img.shields.io/github/last-commit/merlinz01/gnotus)

![Docker Pulls](https://img.shields.io/docker/pulls/merlinz01/gnotus)
![GitHub Stars](https://img.shields.io/github/stars/merlinz01/gnotus?style=flat)
![GitHub Forks](https://img.shields.io/github/forks/merlinz01/gnotus?style=flat)

</div>

## Features

- Lightweight server-rendered pages with fast in-page navigation,
  built with Go and plain JavaScript, with no frontend build step
- A single self-contained server binary, with SQLite for storage
- In-app document creation and editing, in Markdown
- Document history, with the ability to revert to earlier versions
- Public and private documents, and share links for private ones
- Built-in full-text search that tolerates typos, including in private documents
- Upload management for images and other files
- User management with several user roles
- Automatic table of contents
- Customizable site branding with colors and a logo
- Light and dark mode, and responsive layouts for mobile, desktop and print
- Browser caching for fast page loads
- Pages optimized for search engines

## Getting started

Gnotus runs with Docker Compose. Download the Compose file, set your domain and a secret key in `.env`,
and start it, as described in [Deploying Gnotus](docs/deployment.md).

## Documentation

- [Deploying Gnotus](docs/deployment.md), including embedding documents in other sites and IPv6
- [Configuration](docs/configuration.md): the settings and where they're read from
- [Upgrading](docs/upgrading.md), and the image's version tags
- [Backups](docs/backups.md): backing up and restoring the database and uploads
- [Management commands](docs/commands.md), like creating users and exporting documents
- [Development](docs/development.md): running Gnotus from source, the project layout and releasing
- [Changelog](CHANGELOG.md)

## Security

Please report vulnerabilities privately, as described in [SECURITY.md](SECURITY.md).

## License

Gnotus is licensed under the MIT License.
See [LICENSE.txt](LICENSE.txt) for details.
