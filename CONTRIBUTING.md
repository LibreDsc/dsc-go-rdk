# Contributing to dsc-go-rdk

Thank you for your interest in contributing. **dsc-go-rdk** is a zero-dependency Go library for authoring [Microsoft DSC](https://github.com/PowerShell/DSC) command-based resources. This document explains how to set up your environment and what we expect from contributors.

## Prerequisites

Before contributing, ensure you have:

| Requirement               | Version / Notes                                                                                                                                                                                                                                                   |
|---------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| **Go**                    | **Minimum `go 1.26`** (see the `go` line in `go.mod`; use that version or newer).                                                                                                                                                                                 |
| **gofmt**                 | Ships with Go. Run `gofmt -s -w .` before committing; CI-equivalent checks assume `gofmt -s` clean code.                                                                                                                                                          |
| **Microsoft DSC** (`dsc`) | Optional — only needed for the engine round-trip integration test, which needs DSC 3.2 or later. The test skips itself when `dsc` is not on `PATH`. Install via the [DSC releases](https://github.com/PowerShell/DSC/releases) or on Windows: `Install-PSResource -Name PSDSC; Install-DscExe`. |

No other tooling is required — the library has no dependencies beyond the Go standard library.

## Development Workflow

### 1. Clone and prepare

**Fork** the repo on GitHub (if you don't have push access), then clone your fork:

```bash
git clone https://github.com/<your-username>/dsc-go-rdk.git
cd dsc-go-rdk
git remote add upstream https://github.com/LibreDsc/dsc-go-rdk.git
```

(If you have push access, you may clone the main repo and create branches there.)

### 2. Create a branch for your changes

Create a branch from `main` for each change. Do not push directly to `main`.

```bash
git checkout main
git pull upstream main    # or origin main if using main repo
git checkout -b <branch-name>
```

**Branch naming** (common open source practice):

| Prefix      | Use for                                                            |
|-------------|--------------------------------------------------------------------|
| `feat/`     | New features (e.g. `feat/whatif-support`, `feat/schema-overrides`) |
| `fix/`      | Bug fixes (e.g. `fix/nil-pointer`, `fix/exit-code-mapping`)        |
| `docs/`     | Documentation only (e.g. `docs/readme`, `docs/examples`)           |
| `test/`     | Test additions or fixes (e.g. `test/manifest-generation`)          |
| `refactor/` | Code refactoring, no behavior change                               |
| `chore/`    | Maintenance (deps, tooling, config)                                |

Keep your branch short and descriptive. Sync with `main` before opening a PR: `git pull upstream main` (or rebase if you prefer). Push your branch to your fork and open a PR against `main`.

### 3. Run checks before a PR

```bash
gofmt -s -l .        # must print nothing
go vet ./...
go build ./...
go test ./...
```

These are the same gates CI runs (on Linux and Windows). CI additionally runs the engine round-trip test against a real `dsc.exe` on Windows.

To run only a specific test while iterating:

```bash
go test -run TestName -v .
```

### 4. Run the engine integration test (optional)

If you have `dsc` on your `PATH`, the round-trip test exercises the full wire protocol against the real engine:

```bash
go test -run TestDscEngineRoundTrip -v .
```

Without `dsc` installed the test skips itself, so a plain `go test ./...` always works. It also skips in `-short` mode.

To test against a specific engine build, for example a preview, point `DSC_GO_RDK_TEST_DSC` at its executable:

```bash
DSC_GO_RDK_TEST_DSC=/path/to/dsc go test -run TestDscEngineRoundTrip -v .
```

The test runs the engine in a temporary directory and only uses features that DSC 3.2 has. When you change what a generated manifest contains, also load it with the oldest engine you can get: the engine rejects a manifest with a top-level field it does not know.

### 5. Run examples

```bash
cd examples/kvstore
go build -o kvstore .
./kvstore manifest --out-dir .
```

See [examples/kvstore/README.md](examples/kvstore/README.md) for a full `dsc.exe` walkthrough, and [examples/multihost](examples/multihost) for a binary hosting multiple resources, including one with a secret property.

## Ways to Contribute

### Propose a feature

Before implementing a new feature, **open an issue** to propose and discuss it. This helps:

- Align on scope and design before you spend time coding
- Avoid duplicate work if someone else is already working on it
- Get feedback from maintainers early

Include: use case, proposed API or behavior, and any alternatives you considered. Note the project's scope: the `input: env` manifest input method and adapter/importer resource kinds are out of scope by design (see the README).

### Report bugs

Found a bug? **Open an issue** with:

- Steps to reproduce
- Expected vs actual behavior
- Go version, OS, and (if relevant) the DSC engine version (`dsc --version`)
- Minimal code or config that reproduces the problem

### Share testing feedback

Using the library and ran into issues, unclear docs, or confusing behavior? **Raise an issue** even if you're not sure it's a bug. Testers and early adopters are valuable; include as much context as you can (version, setup, what you tried).

### Code contributions

1. **Discuss first** for larger changes — open an issue before a big PR.
2. **Small fixes** (typos, docs, obvious bugs) can go directly to a PR.
3. **Pull requests** — see [What Contributors Must Follow](#what-contributors-must-follow) below.

## What Contributors Must Follow

1. **Code quality**
   - Run `gofmt -s -w .`, `go vet ./...`, `go build ./...`, and `go test ./...` before submitting a PR. PRs must pass CI.
   - Keep the library **zero-dependency** — do not add third-party modules to `go.mod`. This is a core design constraint.

2. **Tests**
   - Add tests for new features and bug fixes.
   - Unit tests go in `*_test.go` files alongside the code.
   - Changes to the wire protocol (stdout framing, exit codes, manifest generation) should be covered by the engine round-trip test where practical.

3. **Commits**
   - Use [conventional commits](https://www.conventionalcommits.org) — these drive the release changelog:
     - `feat: add what-if support` — features
     - `fix: handle nil pointer in schema generation` — bug fixes
     - `docs: update README examples` — documentation
     - `test: add manifest generation tests` — tests
     - `ci: update release workflow` — CI/CD
     - `chore: bump Go version` — maintenance
   - Prefer one logical change per commit.

4. **Pull requests**
   - Open a PR against the default branch (`main`).
   - Describe the change and why it's needed.
   - Reference any related issues.

5. **Scope**
   - Keep changes focused. For larger work, consider splitting into multiple PRs.
   - New capabilities should follow the existing pattern: an interface in [interfaces.go](interfaces.go), dispatch in the runner, and a matching manifest section.
   - Default manifests must stay loadable by DSC 3.2. Anything a newer engine is needed for goes behind an option (`ManifestOptions` exists for that) and is listed with its minimum version in the README.
   - The engine validates what a resource returns against its schema. A property the library adds to output, such as a canonical `_name` or `_inDesiredState`, must also be declared in the generated schema.

## Releasing (maintainers only)

Releases are git tags. Pushing a `v*` tag (e.g. `v0.2.0`) triggers the [release workflow](.github/workflows/release.yml), which runs GoReleaser to create a GitHub Release with a changelog grouped by conventional commit type. Follow [semantic versioning](https://semver.org/): breaking API changes bump the major version (minor while pre-1.0), features bump minor, fixes bump patch.

```bash
git tag v0.2.0
git push origin v0.2.0
```

## Getting Help

| Need | Where |
|------|-------|
| **Feature idea or design discussion** | [Open an issue](https://github.com/LibreDsc/dsc-go-rdk/issues) |
| **Bug report** | [Open an issue](https://github.com/LibreDsc/dsc-go-rdk/issues) with repro steps |
| **Question or general discussion** | [GitHub Discussions](https://github.com/LibreDsc/dsc-go-rdk/discussions) |

We follow typical open source flow: discuss in issues first for non-trivial changes, then implement and open a PR when ready.
