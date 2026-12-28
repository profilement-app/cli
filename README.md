# Profilement CLI

`profilement` sends what a software project uses — its tools, frameworks, libraries and versions, and, if you choose,
topics of your own Git history as tasks — from the project's folder to [Profilement](https://www.profilement.com).
There you check everything on a review page and apply it to a new or an existing project. **Nothing is added before.**

It reads files only, no AI and no upload of code: the manifests and lock files (`composer.json`/`.lock`,
`package.json` with `package-lock.json`, `yarn.lock` or `pnpm-lock.yaml`, `go.mod`, `requirements*.txt`,
`pyproject.toml`, `Gemfile`/`.lock`, `pom.xml`, `build.gradle(.kts)` with Gradle's version catalog
`gradle/libs.versions.toml`, `*.csproj` with the versions NuGet resolved in `packages.lock.json` or
`obj/project.assets.json` and ASP.NET Core for a web project, `Cargo.toml`), the images of
Dockerfiles and Compose files, DDEV's configuration (PHP, Node.js, web server, database, Xdebug), Anodosys's
`ads.json` (the services its development containers require through an extension or install with Cosyses, such as
pgvector by PostgreSQL's script, the language model family a container downloads, their images), the configuration
files of tools (PHPStan, ESLint, Vite, GitHub Actions, GitLab CI, a `justfile` …), the programs shell scripts,
justfiles and Makefiles run (`docker`, `kubectl`, `rsync`, `mysqldump` …) and what they install with Cosyses
(`cosyses Python 3.14` in a container's setup script), the libraries and services
templates load from CDNs (jsDelivr, unpkg, cdnjs, Tailwind's Play CDN, Stripe.js …), and which languages the
project's files are written in. From Composer also the PHP extensions that name a product (`ext-pdo_odbc`: ODBC), and
the packages the project does not require itself but its own code imports (Guzzle, Monolog, the PSR interfaces),
found by the `use` statements in its autoload folders. Dependency folders (`vendor`, `node_modules` …) are skipped,
and so are libraries copied into a web root (`public/`, `htdocs/` …; only its pages' CDN links count) and the
project's own packages (Composer's `path` repositories, and packages cloned from a Git server that is not a public one
such as GitHub, GitLab or Bitbucket, and a Maven project's own parent and modules, which share its groupId); a
tool's folder can name it too (`.ddev`, `.claude`, Magnolia's `light-modules`). Where two files give the same
product, the more exact version of the same release wins (6.3.30 over 6.3); a plugin is named by the label its lock entry gives (a long description followed by " - Name" by that name). Where the catalog is asked
(`add`, `update`, `scan --catalog`), the product such a plugin connects to is added beside it when the catalog knows
it by the label's first word or the package's name ("Mollie Payments" brings Mollie). Your Git topics leave out merges and stashes.

Files Git ignores (local copies, generated reports) are not the project's and are left out; only a tool's own folder and
setup kept out of Git on purpose still count (`.claude`, `.ddev`, `ads.json`, `wp-config.php`). Outside a Git
repository everything is read. A language with only a few files, nearly all in folders such as `tests`, `tools` or
`.github`, counts as used for development only.

In PHP projects it also reads the **design and architecture patterns** the project's own code builds (not those its
framework brings): Repository, Factory, Builder, Strategy, Decorator, Observer, Command, CQRS, Middleware, Pipeline,
Specification, Value Object, Data Transfer Object, Template Method, Hexagonal and Clean Architecture, Domain-Driven
Design, bounded contexts, domain events, Event Sourcing, retries, dead letter queues and more. It reads only the
classes' declarations (names, namespaces, parents, interfaces, attributes, constructors, methods; tests, dependencies and
the files Git ignores, such as framework code copied into the project, skipped), each rule needs a threshold, and each pattern is sent with its evidence (`Repository pattern: 4 classes, e.g.
src/Loans/LoanRepository.php`), which the review page shows; patterns are offered unticked there. `--no-patterns`
leaves them out.

It also sends a **description**: the prose of the manifests' `description`, and the README, without code
blocks, HTML and lines that look like secrets, at most 20,000 characters. Profilement looks for the kind of project,
roles, industries and skills in it and offers them on the review page. `profilement scan --description` shows it;
`--description FILE` sends a text of your own instead, `--no-description` none. `CLAUDE.md` is left out, as it often
holds internal notes; `--claude-md` adds it.

## Install

With [Cosyses](https://www.cosyses.app):

```
cosyses Profilement-CLI 1.1
```

Or download the archive for your system from the [releases](https://github.com/profilement-app/cli/releases), check it
against `SHA256SUMS`, and put `profilement` on your `PATH`.

## Use

1. In Profilement, open your settings page and create a token in the card **Access tokens** (one per computer).
2. Connect this computer:

   ```
   profilement login            # asks for the server (default https://www.profilement.com) and the token
   ```

3. In a project's folder:

   ```
   profilement scan             # shows what would be sent; nothing is sent
   profilement add              # proposes a new project
   profilement update           # proposes an update of one of your projects (the folder's is remembered)
   ```

   `profilement scan --catalog` also says which of the terms Profilement's catalog knows (and under which name or as
   which part of a skill), and which it does not know yet. A name the catalog takes only in a context, such as
   `concurrently` beside npm or `package.json`, counts when the scan found it there: its ecosystem, that ecosystem's
   language, its manifest or its package, which the lookup and suggestions send as the term's contexts. `profilement
   catalog` keeps a copy of the catalog your company sees (fetched again only when it changed; `--search TEXT` finds
   entries by name, translation or synonym), and `profilement lookup NAME… [--kind KIND] [--context WORDS] [--extra
   FILE]` asks which entry each name matches, the same way the review page matches them (`--context`: words the names
   were met beside, comma-separated; in the file, `"contexts"` per term).

   What the catalog lacks can be put on your company's list of terms, where it is reviewed and placed later:
   `profilement suggest NAME… [--kind KIND] [--context WORDS]` (words the names were met beside, comma-separated),
   `--extra FILE` (`[{"name": "pg_trgm", "kind": "skill", "contexts": ["PostgreSQL"]}]`), or `--scan FOLDER` for
   what a folder's scan finds and the catalog does not know. A term from a scan carries what helps place it: the line
   naming it (a manifest's dependency line; never a comment or a line that looks secret), its file, package, version,
   whether only development needs it, its ecosystem (`composer`, `npm` …), how it was found (`dependency`,
   `config-file`, `command` …), and the package's own description and homepage where its lock file or installed
   manifest (`composer.lock`, `node_modules`) gives them. `profilement scan --json` shows the same details.
   `profilement suggestions` lists the company's terms and what became of them (open, accepted with the entry it
   became, declined with the reason), the latest first, with the counts per state. By default it lists the terms the
   CLI suggested, since the list also holds every term of the company's job ads; `--source job|suggestion|catalog|all`
   picks others, `--state open|accepted|declined` one state, and `--limit N` at most N terms (Profilement's default
   5000, at most 20000). `--json` prints `{"counts": {"open", "accepted", "declined"}, "terms": […]}`.

   Names and packages that say nothing about a project, such as a label of your own, can be left out of every scan:
   `profilement exclude NAME…` (case ignored; `acme/*` for every package of the vendor acme), `--remove NAME…` to
   take them off, no names to list them. The list stays in your settings on this computer; `scan` says what it left out.

   `add` and `update` list your own commits (by `git config user.email`, on every branch, without merges) grouped
   into topics — a ticket like `SHOP-123`, an issue `#42`, a conventional commit's scope `feat(checkout): …`, else
   each commit's subject — and ask which become tasks. Topics with a ticket or scope are suggested (marked `*`).
   Only the topics you choose are sent: their title, dates and number of commits, never the commits themselves.

4. Open the printed review page, tick what applies, and apply it.

Options of `add` and `update`: `--name NAME` (add), `--project CODE` (update), `--no-git`, `--author EMAIL`,
`--topics LIST` (the topics without asking: `1,3-5`, `all`, `none`, `suggested`), `--tasks FILE` (more tasks beside the
topics, a JSON list of `{"title", "started_on", "ended_on"}`; the dates, `YYYY-MM-DD`, may be left out), `--extra FILE` (more terms, a JSON
list of `{"name", "version", "file", "dev", "kind"}`; `kind` is `skill` (the default), `classification` (a kind of
project), `role` (your role in it) or `industry` (the customer's)), `--description FILE`, `--no-description`,
`--claude-md` (add the project's `CLAUDE.md`), `--claude-notes` (add the notes Claude Code keeps on the folder to the description: they are working notes and may hold
what you would not send, so check them with `profilement scan --description --claude-notes` first), `--no-patterns`, `--yes` (ask
nothing; the suggested topics), `--json` (the answer as JSON). `profilement scan --json`, `profilement topics --json`
and `profilement projects --json` print what they list as JSON.

## Claude Code plugin

The plugin lets Claude do the same from a Claude Code session in the project's folder, and add what files alone
cannot tell: the external services, integrated systems, platforms and protocols the code shows (Stripe, SAP, AWS,
OAuth 2.0 …), the kind of project, your role and the industry, and a short business description it writes and shows you
first (without prices, hours, names or anything internal). It uses the CLI above (install and `profilement login` first); Claude never sees your token.

```
/plugin install profilement --marketplace profilement-app/cli
```

(or `/plugin marketplace add profilement-app/cli`, then `/plugin install profilement@profilement`). Then, in a
project's folder:

```
/profilement:add [name]          propose this folder as a new project
/profilement:update [code]       propose an update of one of your projects
```

Claude runs `profilement scan`, searches the project for more, checks everything against the catalog and names what
it does not know yet (candidates for the catalog), shows you your Git topics to choose from, summarizes and asks
before sending, and gives you the review page's address. Afterwards it offers to put the candidates on your company's
list of terms. The plugin lives in `claude-plugin/`, its
marketplace in `.claude-plugin/marketplace.json`; check both with `claude plugin validate .`.

## Security

- The token is a personal access token of your Profilement account, limited to sending proposals, listing your
  projects, reading the catalog and suggesting terms for it. It is kept in your user's configuration folder (`profilement/config.json`, readable by you only) and can
  be deleted any time on your settings page.
- Only `https` servers are accepted (`http` only on this computer), redirects are never followed, and the remote of
  your Git repository is sent without credentials.
- `$PROFILEMENT_URL`, `$PROFILEMENT_TOKEN` and `$PROFILEMENT_CONFIG` override the settings (for CI).
- `$PROFILEMENT_INSECURE_TLS=1` skips the check of the server's certificate. Use it only for a development server of
  your own with a self-signed certificate, never against www.profilement.com.

## Development

Go 1.27, standard library only (`cosyses Go 1.27`).

```
go vet ./...
go test ./...
go build -o build/profilement ./cmd/profilement
```

### Against a development server

A Profilement running on your own computer, e.g. at `https://dev.profilement.com` with a self-signed certificate:
create a token on its settings page, then use the build with its own configuration file, so the login for the real
server stays apart:

```
export PROFILEMENT_INSECURE_TLS=1 PROFILEMENT_CONFIG=~/.config/profilement-dev/config.json
build/profilement login --server https://dev.profilement.com
cd ~/projects/some-project && /path/to/build/profilement scan
```

The review page links point at the development server.

Every push and pull request is checked (`gofmt`, `go vet`, `go test`; `.github/workflows/check.yml`).

**Releases follow the app's version**: once a release of Profilement (`profilement-app/app`) has been deployed, its
workflow starts `.github/workflows/release.yml` here with its tag. It checks and tests `master` and, only if everything
passes, builds the binaries for Linux, macOS and Windows (amd64 and arm64) with `SHA256SUMS` and creates a release with
exactly the app's tag, so a CLI version always fits the server's API. A tag released already is skipped. By hand:
**Actions › Release › Run workflow** with the version.

## License

MIT, see [LICENSE](LICENSE).
