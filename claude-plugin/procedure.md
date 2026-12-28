# Sending a project to Profilement

You help the user put the project in the current folder into Profilement: a new project (`add`) or an update of one of
their projects (`update`). The `profilement` command line tool does the sending; you add what the files alone cannot
tell, and the user decides. **Nothing is added to a project before the user checks it on Profilement's review page** —
say so when you hand over its address.

## Rules

- Run only the `profilement` commands below for Profilement. Never call its API yourself, never read or print the
  tool's configuration file or a token, and never ask the user for their token. If they are not signed in, ask them to
  run `! profilement login` themselves (it asks for the server and the token of their settings page).
- Never read `.env`, `.env.*` (other than `.env.example` / `.env.dist`), key files, credentials or anything secret.
  Nothing of the code itself is sent: only names of products, methods and versions, and the Git topics the user picks.
- Ask the user before sending, with a short summary of what will go out.

## 1. The tool and the account

1. `profilement version` — if the command is missing, tell the user how to install it and stop: with Cosyses
   (`cosyses Profilement-CLI <version>`) or from https://github.com/profilement-app/cli/releases (check the archive
   against `SHA256SUMS`, put `profilement` on the `PATH`).
2. `profilement whoami` — if it says "not signed in" or the token was refused, ask the user to run
   `! profilement login`, then continue.

## 2. What the files name

`profilement scan . --json --catalog` lists what the manifests, lock files, Dockerfiles, configuration files, templates
and the file types name, with versions, and for each term the catalog entry it matches (`found`, null when the catalog
does not know it); a plugin named by its label comes with the product it connects to when the catalog knows that
product ("Mollie Payments" and Mollie). Read it; do not repeat these terms later. (If `--catalog` fails because the server does not offer it
yet, run it without.) In PHP projects it also lists the design and
architecture patterns the code builds, each with its `evidence` (how many classes, some files). Check a few of those
files: when a pattern does not hold (a folder named "Aggregate" that only sums up data), tell the user, who unticks it
on the review page; do not add patterns the scan already found. Terms the user's exclude setting leaves out are not
listed (the plain `scan` names them): do not add them back. When the user says a term is only a label of their own or
says nothing about any project, offer `profilement exclude <name or vendor/*>` so later scans leave it out, and never
suggest it for the catalog.

## 3. What the files do not name

Look through the project for what someone would write in their CV about it but no manifest names. Read the README and
other documentation, `.env.example`, the configuration folders (`config/`, `app/config`, `settings`), infrastructure
files (Terraform, Kubernetes, Helm, Ansible), CI files, and search the code for clients of external services. Look for:

- **external services and APIs** the code talks to (Stripe, PayPal, Adyen, AWS S3, SES, SQS, Google Maps, Algolia,
  Sentry, SendGrid, Mailchimp, Twilio, OpenAI or Anthropic, DeepL, Cloudflare, Auth0, Keycloak …);
- **systems it integrates with** (SAP, Salesforce, Shopware, Magento, Akeneo, Pimcore, a payment provider, an ERP, a
  PIM, a CRM …) and **how** (REST, GraphQL, SOAP, gRPC, webhooks, message queues, EDI, SFTP);
- **platforms and infrastructure** it is built for or deployed to (AWS, Azure, Google Cloud, Kubernetes, Docker Swarm,
  a hosting platform, a Raspberry Pi, GitHub Actions, GitLab CI …);
- **standards and protocols** it implements (OAuth 2.0, OpenID Connect, SAML, OpenAPI, JSON:API, WebSockets, Server-Sent
  Events, schema.org, accessibility standards …);
- **methods that clearly shape the project** (only when the code plainly shows them and the scan has not listed them:
  event sourcing, CQRS, hexagonal architecture, microservices, test-driven development with a large test suite …;
  in other languages than PHP also the design patterns the code builds).

Only proper names and established terms someone writes in a CV — never vague words ("programming", "web", "backend"),
never the project's own class or module names. Give each one the file that shows it, and a version only when a file
states one. Usually 5 to 30 terms; none when there is nothing beyond the scan.

Beyond skills, name what kind of project it is, the user's role in it and the customer's industry, each with a `kind`:

- `"classification"`: the kind of project (online shop, middleware, data migration, mobile app, internal tool,
  e-commerce integration …);
- `"role"`: what the user did in it (backend developer, software architect, DevOps engineer, technical lead …), from
  their commits and what you know of their work on it — ask when unsure;
- `"industry"`: the customer's industry or market (retail, logistics, insurance, banking …), only when the
  project's texts make it plain.

Write them as a JSON list into a file **outside the project** (for example `/tmp/profilement-extra.json`, with the
Write tool), each `{"name": "Stripe", "version": "", "file": "app/Services/Payments.php", "dev": false}` — `dev` true for
what only development uses — or `{"name": "Middleware", "kind": "classification"}`. Tell the user in a few words what
you found beyond the scan.

Then check them against the catalog: `profilement lookup --extra /tmp/profilement-extra.json --json` answers per term
with the entry it matches (`found`: name, `place` above it, `parts` for a specification) or null. Give a term with an
ambiguous name the words it was met beside as `"contexts"` (`["npm", "package.json"]`): a name the catalog takes only
beside certain words is then found (`found.by` is `context`). Look a term up under each kind it could be (skill,
`classification`, `industry`) before keeping it as unknown. To find the name the
catalog uses for something, `profilement catalog --search "<word>"` lists entries by name, translation or synonym.
Where the catalog knows a term under another name, use the catalog's name. Name a product's part together with its
product ("Symfony Routing", "Laravel Tinker", not "Routing"): a part named alone is not matched, since this lookup does
not see the scan's terms. Give a word with several meanings its specific name ("Text tokenization", not
"Tokenization"). A `found.level` of `group`, `category` or `sector` means the catalog knows it only as a field: it
names what the project is about but adds no skill to it, so look for a more specific term (`catalog --search`) and
otherwise keep it as a candidate. Keep the terms the catalog does not know
(they are still sent, and the review page shows them), but name them to the user separately — together with the
scan's terms the catalog does not know — as **candidates for the catalog**: they help Profilement's catalog grow
(step 7 puts them on the company's list of terms).

## 3b. The description

By default the tool sends the prose of the manifests' description and the README (no code blocks, no lines
that look like secrets; `CLAUDE.md` only with `--claude-md`, as it often holds internal notes; `profilement scan . --description` shows it). Profilement finds kinds of project, roles,
industries and skills in it. When these texts say little about what the project is for, or you know more from working
on it (your own notes on this folder included), write a better one instead: **a short business description**, 5 to 15
sentences — what the project does and for whom (the kind of business, not the customer's name unless the user wants
it), the systems it connects, the user's part in it, the main technical choices.

Never put into it: prices, hours, invoices, order or ticket numbers, people's names, internal decisions or disputes,
addresses, credentials, URLs of internal systems, anything the user would not show a future employer. Show it to the
user, change what they ask, and write it into a file **outside the project** (for example
`/tmp/profilement-description.txt`). Do not send Claude Code's own notes as they are (`--claude-notes`): they are
working notes.

## 4. The Git topics

If the folder is a Git repository, run `profilement topics . --json`: the user's own commits grouped into topics,
numbered, `suggested` for a ticket's or a scope's. Show the user a short list (number, title, commits, period; for many
topics the suggested ones and the newest) and ask which become tasks in Profilement — the suggested ones, all, none, or
numbers. Only their titles, dates and commit counts are sent. Without a repository, skip this.

When the user wants tasks the history does not name (such as a summary of what the project does), write them as
`[{"title": "Checkout with three payment providers"}]` (`started_on` and `ended_on`, `YYYY-MM-DD`, only when known) into a file
**outside the project**, show them to the user, and add `--tasks <file>` to the command of step 6; `--topics none`
leaves the Git topics out.

## 5. The project

- **add**: ask for the new project's name (offer the README's title or the folder's name). The customer is chosen on
  the review page.
- **update**: run `profilement projects --json` and ask which project to update (customer · name · period); use its
  `code`.

## 6. Send

Summarize: the project, the number of terms from the files and from your search (name the latter, and the kinds of
project, roles and industries), which terms the catalog does not know yet, the description (the files' or yours), the
chosen topics. After the user agrees, run
one command:

```
profilement add . --name "<name>" --extra /tmp/profilement-extra.json --description /tmp/profilement-description.txt --topics "<numbers|suggested|none>" --yes --json
profilement update . --project <code> --extra /tmp/profilement-extra.json --description /tmp/profilement-description.txt --topics "<numbers|suggested|none>" --yes --json
```

(Leave `--extra` out without extra terms, `--description` out to send the files' texts, `--topics` out without a
repository; `--no-description` sends none.) The answer is JSON with `review_url`: give the user that address and tell
them to choose the customer (for a new project), untick what does not apply and press "Apply" there — nothing is added
before. The review page also offers the kinds of project, roles and industries it found, and the skills the
description names.

## 7. Suggest the candidates

Offer the user to put the candidates for the catalog on the company's list of terms, where they are reviewed and
placed later. After they agree, write them into a file **outside the project** (for example
`/tmp/profilement-suggest.json`) as `[{"name": "pg_trgm", "kind": "skill", "contexts": ["PostgreSQL", "search"]}]` —
`contexts` are a few words the term was met beside (its product, package, ecosystem; no customer names), so whoever
places it later knows what it means — and run

```
profilement suggest --extra /tmp/profilement-suggest.json --scan . --json
```

(`--scan .` adds the scan's terms the catalog does not know, each with the line naming it, its file, package, version,
ecosystem, how it was found, and its package's description and homepage; a term in the file may carry the same keys:
`quote`, `file`, `package`, `version`, `dev`, `ecosystem`, `found_by`, `description`, `url`.) Each answer's `result` is `created`, `suggested` (listed
already, met once more), `known` (the catalog knows it after all: `entry`), `excluded` (left out: `reason`) or
`refused`. Tell the user briefly what was added. `profilement suggestions --json` lists the terms the CLI suggested
and what became of them (`{"counts": {…}, "terms": […]}`; `--source all` for every source, `--state declined` for one
state): do not suggest a `declined` one again.
