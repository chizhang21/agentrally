# Third-party software

AgentRally source is licensed under Apache-2.0. Dependencies
retain their own licenses; this license does not relicense third-party work.

Key dependencies include Gin (MIT), Kubernetes client-go/apimachinery (Apache-2.0),
pgx (MIT), and modernc SQLite (BSD-3-Clause). SQLite itself is public domain. This summary is not the complete
binary attribution list.

Before distributing binaries or images, run `make licenses` with
`github.com/google/go-licenses/v2@v2.0.1` installed. The command resolves the exact
module graph for each executable, writes a CSV inventory and copies required
license/notice files into `dist/licenses/`. Include that directory, this file,
LICENSE and NOTICE with the release archive. Review unknown licenses or tool
failures before distributing. Build-tool dependencies are separate from linked
runtime dependencies. Swagger UI 5.33.1 (Apache-2.0) is vendored under
`orchestrator/internal/httpapi/documentation/`; its LICENSE is embedded and served
at `/docs/LICENSE`. The source archive is pinned and SHA512-checked by
`scripts/update-api-docs.py`. CI generates and retains the complete attribution artifact.

Upstream tool: https://github.com/google/go-licenses

The console embeds first-party JavaScript and CSS and links only the Go standard
library. Prettier and Playwright are development/test tools; they are not shipped
in the console image. Backend and UI license reports are generated together.

E2B protocol definitions and generated bindings: Apache-2.0; pinned SDK REST
schema and SDK test dependencies: MIT. The [source lock](api/compat/e2b/source-lock.json)
records the E2B upstream commit and checksums; the imported protocol files are
unmodified. Adjacent upstream license files retain attribution. Generated Go
bindings use the same wire contract. The execution image also includes Python,
Bash and GNU coreutils with their distribution license notices.
