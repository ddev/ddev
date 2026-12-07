# Collector and dashboard

Run by `.github/workflows/perf-collect.yml` on a schedule, after the nightly
`perf-*.yml` (Buildkite) and `perf-linux.yml` (GitHub Actions) benchmark jobs
should have finished.

- `collect.js` pulls every `perf-result*.json` artifact from the latest passed
  build of each Buildkite pipeline listed in `pipelines.json` (a build can hold
  more than one -- `perf-macos-shared-providers.yml` runs five providers as
  separate jobs in the same build), plus the latest successful `perf-linux.yml`
  run's artifact, and appends one line per leg to `history.ndjson` on the
  `performance-data` branch.
- `detect-regressions.js` reads that `history.ndjson` and files
  `perf-regression` issues for sustained slowdowns; see
  [Regression signal](#regression-signal).
- `collect-test-runtime.js` is a separate dataset: total runtime per CI test
  type (`golang-nginx-fpm`, `macos-lima`, `quickstart`, etc.), not narrow
  synthetic benchmarks. It pulls completed `main`-branch runs for every
  GitHub Actions workflow in `test-workflows.json` via `gh api`, plus finished
  `main`-branch builds for every Buildkite pipeline in `test-pipelines.json`
  (the actual Go-test-suite pipelines -- `macos-lima`, `wsl2-mirrored`, etc. --
  not the nightly `ddev-perf-*` benchmarks in `pipelines.json`). No test
  instrumentation required for this dataset. It appends one row per run/build
  to `test-runtime-history.ndjson`, with `wall_clock_s` (queue-excluded
  duration) and `compute_s` (summed job duration, so a run split into more
  than one job -- podman-rootless's testpkg/testcmd, WSL2 NAT -- reports real
  CPU-minutes, not just the longest job) plus a `jobs[]` breakdown with each
  job's runner labels (GitHub Actions labels or Buildkite agent `meta_data`
  tags, e.g. `os=macos`, `lima=true`). Incremental by default (derives
  `--since` from the newest timestamp already in the history file, with a
  1-day overlap); pass `--since=YYYY-MM-DD` to backfill further back. Reruns
  are recorded as distinct points (keyed on source + workflow + run/build
  number + attempt), not deduped away, since a flaky-test rerun is itself a
  real measurement. `BUILDKITE_API_TOKEN` is the same one `collect.js` uses;
  if unset, the Buildkite side is skipped (not an error), same tolerance.
  Complements the per-test data gotestsum writes when `GOTESTSUM_JSONFILE_DIR`
  is set (see `Makefile`) -- that's per-Go-test detail uploaded as a build
  artifact (GitHub Actions via `actions/upload-artifact`, Buildkite via
  `buildkite-agent artifact upload` in `test.sh`) by the workflows that run
  `make test`; this script is the per-test-type total that also covers
  non-Go workflows like Quickstart.
  `test-pipelines.json`'s comment explains how its original slugs were
  confirmed live (`bk pipeline list --org ddev`) against several
  retired/legacy pipelines the Buildkite API still returns -- see #8695.
  `macos-socktainer` and `macos-kiri` were added later, with the slugs their
  `.buildkite/*.yml` files link to.

  `perf-collect.yml`'s `workflow_dispatch` has a `fresh` input (wipes
  test-runtime-history.ndjson before collecting, instead of appending) and a
  `since` input (overrides the default 7-day backfill window). Since the
  collector dedupes by run/build identity, adding a field to the row schema
  only appears on rows collected *after* that change -- `fresh=true` (with
  `since` set far enough back) re-derives every existing row from GitHub's
  and Buildkite's own retained history, rather than leaving old rows
  permanently missing the new field until enough new data dilutes them.

  For GitHub Actions runs GitHub itself marked `failure`, the collector also
  downloads that run's gotestsum artifact and checks which of
  `testnotddevapp.ndjson`/`testddevapp.ndjson`/`testcmd.ndjson` exist, adding
  a `stage_analysis` object to the matching job in `jobs[]`. The Makefile's
  target chain (`test: testpkg testcmd`; `testpkg: testnotddevapp
  testddevapp`) means a failure in an earlier target aborts the rest --
  GNU Make's default behavior on a non-zero recipe -- so a target whose
  jsonfile never got written never ran. `stage_analysis.truncated` is true
  when that happened (the run's `wall_clock_s`/`compute_s` reflect only part
  of a full run, not a real completion -- exclude these from duration trends
  the same way cancelled runs already are); `failed_at_stage` names the
  target that never ran; `failing_tests` lists the actual failing test names
  from whichever stage did run last. No artifact match (the common case
  before this was added; also still true for Buildkite, since this collector
  doesn't fetch its gotestsum artifacts yet -- see HANDOFF.md) just means no
  `stage_analysis` -- not an error.
  `makeTargetFromArtifactName`/`analyzeStageDir` in the script are pure
  functions verified against fixture data (no jest/mocha dependency here, so
  ad hoc rather than a committed test file -- same as `collect.js`).
- `collect-per-test.js` is a third dataset: individual Go test durations, not
  per-workflow totals. It's a second pass over `test-runtime-history.ndjson`
  (run right after `collect-test-runtime.js` in `perf-collect.yml`, reading
  that file rather than re-querying GitHub/Buildkite for run lists): for
  each run/build not yet processed, it downloads that run's gotestsum
  artifact (the same one `enrichFailedGithubRuns()` above reads, plus the
  Buildkite equivalent uploaded by `test.sh`) and appends one row per
  qualifying top-level Go test to `per-test-history.ndjson`. "Qualifying"
  means the test took at least `MIN_ELAPSED_S` (5s) or failed outright --
  recording all ~600 top-level tests on every run would grow this dataset
  orders of magnitude faster than `test-runtime-history.ndjson` for little
  benefit, since the tests worth trend-tracking are the slow ones (#8696's
  premise) and any that fail, not the hundreds of sub-second ones. Subtests
  (a `Test` name containing `/`) are excluded, matching the top-level-only
  scope #8696's own method notes used.

  Tracks its own cursor (`per-test-cursor.json`, next to the dataset) rather
  than deriving `--since` from the data file's own timestamps the way the
  other two collectors do: a run that qualifies for processing but produces
  zero qualifying test rows (every test fast and passing) would otherwise
  leave no trace in `per-test-history.ndjson` and get reprocessed forever.
  The cursor records "attempted," not just "found something." Content is
  still deduped by identity too (source + workflow + run/build + attempt +
  package + test), so a `--since` backfill re-processing older runs doesn't
  double-count.

  Pruned to a trailing `RETENTION_DAYS` window (180 days -- double the
  90-day retention the raw gotestsum build artifacts already get) on every
  run, so the file stays bounded for a dashboard that parses it client-side
  rather than growing forever; this is a deliberate cap for dashboard load
  time, not a claim of true permanence -- see the constant's comment if that
  tradeoff needs revisiting.

  `extractTestEvents()` (the test2json parser) is a pure function verified
  against fixture data, same ad hoc approach as `collect-test-runtime.js`'s
  pure functions.
- `last-ran-index.js` keeps a fourth file from the same artifacts
  `collect-per-test.js` downloads (passed `--last-ran=`): `last-ran.json`,
  one entry per package and test name, subtests included, holding only the
  latest run in which it passed or failed (time, leg, outcome, run URL) and
  the latest run in which it skipped (the same, plus the `file.go:N: text`
  line the skip printed). Nothing is filtered by duration, so it covers
  every test that ran, at a few thousand entries rather than one row per
  run. Entries with nothing newer than 90 days (`INDEX_RETENTION_DAYS`, the
  artifact retention) are pruned; `covers_since` records how far back the
  file's history goes. When the file does not exist yet, the collector
  reaches back 30 days instead of starting from its cursor, so the first
  report has a full window; per-test rows are deduped, so the overlap only
  costs downloads.

  `report-tests-not-run.js` reads it every Monday from
  `.github/workflows/tests-not-run.yml` and lists, for a window of 14 days
  by default (`window_days` on a manual dispatch):
    - tests and subtests whose only outcomes in the window were skips, with
    the skip message;
    - every top-level `func TestXxx(t *testing.T)` in a package `go list
    ./...` finds for linux, darwin, or windows that has no outcome at all in
    the window. This catches whole packages that no `make` target passes to
    `go test`;
    - entries in `.github/tests-not-run-in-ci.yml` that match no test.

  Each entry links to its `file:line` at the swept commit. The workflow
  opens a single issue titled `CI: Go tests that ran in no CI job`,
  rewrites its body on later runs, and closes it when the list is empty.
  `.github/tests-not-run-in-ci.yml` holds the tests CI deliberately does
  not run, each with a required reason; a test that runs only in a job that
  runs rarely can instead get a longer `window_days` there. When
  `covers_since` is newer than the window start, the report says the index
  is incomplete and the workflow leaves the issue alone. Only `main` runs
  count, and only legs that upload gotestsum results: Quickstart (Bats),
  the Windows installer pipeline (plain `go test`), and Buildkite legs
  without `BUILDKITE_API_TOKEN` contribute nothing. Run it locally with:

  ```bash
  git fetch origin performance-data
  git show origin/performance-data:ci/tests/last-ran.json > ~/tmp/last-ran.json
  node perf/collector/report-tests-not-run.js --index=$HOME/tmp/last-ran.json \
    --allowlist=.github/tests-not-run-in-ci.yml
  ```

- **Two separate dashboard pages, not one page with a dataset switcher.**
  The nightly perf benchmarks and CI test runtime are unrelated datasets for
  unrelated audiences -- the perf numbers are plausibly public-interesting
  (DDEV's speed across Docker providers); CI build times never are (see
  HANDOFF.md). An earlier version of this put both behind one `<select>` on
  one page; that implied a relationship between them that doesn't exist, so
  it was split.
    - `dashboard-common.js` + `dashboard-common.css` are the shared engine and
    styling both pages use -- everything dataset-agnostic (trend/compare
    chart drawing, the workflow/runner checkbox boxes, CSV export). A page
    calls `initDashboard(config)` once with its own small config object
    (which file to fetch, how to key/filter/format its rows); there's no
    dataset switching inside the engine itself.
    - `perf-dashboard.html` is the nightly perf benchmarks page (deploys as
    `/perf/index.html`): filterable by metric and by leg
    (platform/arch/docker provider). Two views: a per-metric trend line over
    time (the default), and a "Compare environments" bar chart -- one bar
    per leg, the median of its last 7 nightly runs for the selected metric,
    sorted fastest to slowest. The bar chart deliberately doesn't normalize
    for the fact that legs run on different physical/virtual machines --
    it's comparing Docker-provider/platform overhead, which is the point,
    not controlling for hardware.
    - `ci-dashboard.html` is the CI test-runtime page (deploys as
    `/perf/ci/index.html`): same trend/compare views, filterable by test
    type and (for Buildkite pipelines) by runner machine -- see
    `collect-test-runtime.js`'s section above for what the data means.
    - `per-test-dashboard.html` is the per-test timing page (deploys as
    `/perf/ci/tests/index.html`): a sortable, searchable table of every
    tracked test (see `collect-per-test.js` above for what "tracked" means),
    showing its latest duration, trailing median, and percent change: a row
    over 20% above its trailing median (same threshold and red as the other
    two pages' per-point regression flag) is highlighted. Clicking a row
    draws that one test's duration over time. Unlike the other two pages,
    this one doesn't use `dashboard-common.js` -- its data shape (one row
    per test, grouped and summarized client-side) doesn't fit that engine's
    per-leg checkbox/trend model, and a checkbox per tracked test wouldn't
    scale the way a search box does. It does reuse `dashboard-common.css`
    for visual consistency.
    - Both pages have a "Download CSV" link exporting the rows behind whichever
    chart and filters are currently on screen -- for slide decks or
    spreadsheets, so numbers quoted from a presentation match what the
    dashboard shows.

None of the three collector steps deploy to GitHub Pages directly. A repo has
only one Pages site, and `.github/workflows/docs-publish.yml` already deploys
the docs there on every push to `main`/`stable` -- deploying the dashboards
separately would race it and the two would overwrite each other. Instead,
`perf-collect.yml` commits the perf-benchmark files (`history.ndjson`,
`index.html`, `dashboard-common.js`, `dashboard-common.css`) at the root of
the `performance-data` branch, the CI-test-runtime files
(`ci/test-runtime-history.ndjson`, `ci/index.html`) under its `ci/`
subdirectory, and the per-test files (`ci/tests/per-test-history.ndjson`,
`ci/tests/index.html`, plus the collector's own `ci/tests/per-test-cursor.json`
bookkeeping file and the `ci/tests/last-ran.json` index) under `ci/tests/`, then (if anything changed) triggers
`docs-publish.yml`, which checks out that branch and folds all three into the
site under `/perf/`, `/perf/ci/`, and `/perf/ci/tests/` respectively.

## One-time manual setup

These can't be done from the repo itself:

1. Add a `BUILDKITE_API_TOKEN` item (read access to builds and artifacts;
   Buildkite dashboard → your user → API Access Tokens) to the `test-secrets`
   1Password vault used by the `TESTS_SERVICE_ACCOUNT_TOKEN` repo secret.
2. Once the `.buildkite/perf-*.yml` pipelines exist in the Buildkite dashboard
   (see `perf/README.md`), update `pipelines.json` with their real slugs —
   the ones checked in are suggested names, not guaranteed to match what
   was actually created.

## Regression signal

Two signals use the same history:

- **Dashboard flag**: `dashboard-common.js` marks in red any point more than 20% above the
  trailing median of the last 10 points for its leg and metric, on all three pages. It is a
  visual cue only, and single-night noise trips it often.
- **Regression alerts**: `detect-regressions.js` runs in `perf-collect.yml` after collection,
  on `history.ndjson` only. It first reduces each leg and metric to one value per UTC date
  (the median of that night's runs). It then takes the median of the 14 nights before the last
  3, and flags the metric when each of the last 3 nights is above the largest of +20%, +2s, and
  +3σ (σ estimated from the median absolute deviation). It skips legs with no result in the
  last 3 days.

  Each flagged leg gets one open issue labeled `perf-regression`, titled
  `Nightly perf regression: <leg>`, with the metrics, values, and a compare link for the
  commits between the last good and first slow night. When results record a `runner`, the issue
  names the machine behind each recent night and counts the baseline nights per machine, because
  a leg whose agent tags match several testbots can look slower just by moving to another one.
  The first slow night is the start of the unbroken run of nights above the threshold, which can
  begin before the last 3. While that
  issue is open, the check comments on it only when another metric on that leg regresses;
  closing it is left to a person. After that, an issue closed since the slowdown began still
  counts as covering it, so a regression accepted as explained is not filed again. The check
  runs as its own `detect-regressions` job, the only one with `issues: write`. Runs on any
  branch other than `main` are dry runs that only write the step summary.

  Replayed over the history from August to early November 2026, the rule raised 6 alerts across
  12 legs. Run it locally against the published data with:

  ```bash
  git fetch origin performance-data
  git show origin/performance-data:history.ndjson > ~/tmp/history.ndjson
  node perf/collector/detect-regressions.js ~/tmp/history.ndjson --dry-run
  ```
