"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const root = path.resolve(__dirname, "../..");
const read = name => fs.readFileSync(path.join(root, name), "utf8");
const workflow = read(".github/workflows/release.yml");

test("only GitHub Actions publishes; local build and test packaging remain", () => {
  for (const name of ["scripts/release.sh", "scripts/release-beta.sh", "tests/release/release-script.sh", "tests/release/release-beta-script.sh"]) {
    assert.equal(fs.existsSync(path.join(root, name)), false, name);
  }
  for (const name of ["scripts/build-release-assets.sh", "scripts/build-test-package.sh", "scripts/build-local-test-package.js"]) {
    assert.equal(fs.existsSync(path.join(root, name)), true, name);
  }
  for (const name of ["Makefile", "docs/current-production-release-process.md", "docs/npm-trusted-publishing.md"]) {
    assert.doesNotMatch(read(name), /scripts\/release(?:-beta)?\.sh/);
  }
});

test("release PRs require Linux and Windows only; branch pushes do not trigger a run", () => {
  assert.match(workflow, /^on:\s+pull_request:\s+branches: \[release\]\s+push:\s+tags: \["v\*"\]\s+permissions:/m);
  const checks = workflow.slice(workflow.indexOf("  checks:"), workflow.indexOf("  publish:"));
  for (const job of ["checks", "windows-security"]) {
    assert.ok(checks.includes("  " + job + ":\n    if: github.event_name == 'pull_request'\n"), job);
  }
  assert.deepEqual([...checks.matchAll(/runs-on: (\S+)/g)].map(match => match[1]), ["ubuntu-latest", "windows-latest"]);
  assert.doesNotMatch(workflow, /macos|matrix:|workflow_call|labeled/i);
  assert.match(checks, /runs-on: windows-latest/);
  assert.match(checks, /name: Windows npm installation regression\s+run: node --test scripts\/install.test.js/);
  assert.match(checks, /run: go test -timeout 3m .*TestSaveDialog/);
  assert.match(checks, /make release-check/);
  assert.match(checks, /name: Install pinned linter\s+env:\s+GOTOOLCHAIN: auto\s+run: go install/);
  assert.match(checks, /golangci-lint run --enable=exhaustive/);
  assert.doesNotMatch(checks, /: write|npm publish|release-metadata\.js/);
});

test("macOS tests run separately only when explicitly requested on a release PR", () => {
  const mac = read(".github/workflows/macos.yml");
  assert.match(mac, /^on:\s+pull_request:\s+branches: \[release\]\s+types: \[labeled\]\s+permissions:\s+contents: read\s+jobs:/m);
  assert.match(mac, /if: github\.event\.label\.name == 'ci:macos'\s+runs-on: macos-latest/);
  assert.match(mac, /run: make release-check/);
  assert.match(mac, /run: golangci-lint run --enable=exhaustive/);
  assert.doesNotMatch(mac, /: write|secrets\.|npm publish|release-source\.js|pull_request_target/);
});

test("tag publication does not depend on skipped jobs or rerun PR tests", () => {
  const job = workflow.slice(workflow.indexOf("  publish:"));
  assert.match(job, /if: github\.event_name == 'push' && github\.ref_type == 'tag' && github\.repository == 'qfeius\/contract-cli' && !github\.event\.deleted/);
  assert.doesNotMatch(job, /needs:|release-check|golangci-lint|go test|node --test/);
  assert.match(job, /fetch-depth: 0/);
  assert.match(job, /pull-requests: read/);
  assert.match(job, /actions: read/);
  assert.match(job, /contents: write/);
  assert.match(job, /id-token: write/);
  assert.match(job, /GH_TOKEN: \$\{\{ github\.token \}\}/);
  const metadata = job.indexOf('node scripts/release-metadata.js "$GITHUB_REF_NAME"');
  const ancestry = job.indexOf("git merge-base --is-ancestor HEAD refs/remotes/origin/release");
  const source = job.indexOf("node scripts/release-source.js");
  assert.ok(metadata >= 0 && metadata < ancestry && ancestry < source && source < job.indexOf("uses: goreleaser/"));
});

test("release workflow publishes through GoReleaser before npm", () => {
  assert.match(workflow, /steps\.metadata\.outputs\.channel/);
  assert.equal((workflow.match(/make release-assets/g) || []).length, 1);
  assert.equal((workflow.match(/npm publish/g) || []).length, 1);
  assert.doesNotMatch(workflow, /gh release create|--clobber|contains\(github\.ref_name, 'beta'\)/);
  assert.match(workflow, /sha256sum -c checksums\.txt/);
  assert.match(workflow, /npm pack --dry-run/);
  assert.match(workflow, /npm publish --provenance/);
  assert.match(workflow, /uses: goreleaser\/goreleaser-action@v6\s+with:\s+version: v2\.20\.1\s+args: release --clean\s+env:\s+GITHUB_TOKEN: \$\{\{ github\.token \}\}/);
  const release = workflow.indexOf("uses: goreleaser/goreleaser-action@v6");
  const prepare = workflow.indexOf("- name: Prepare package");
  const build = workflow.indexOf("make release-assets");
  const publish = workflow.indexOf("run: npm publish");
  assert.ok(release < prepare, "GoReleaser must run before package.json is made dirty");
  assert.ok(prepare < build && build < publish, "npm must use tag metadata and built assets");
  assert.doesNotMatch(workflow, /continue-on-error: true|if: always\(\)/);
});

test("tag source uses the merged release PR head, including fork runs without pull_requests", () => {
  const { verifyReleaseSource } = require("../../scripts/release-source.js");
  const pr = { number: 44, merged_at: "2026-12-29T02:19:06Z", base: { ref: "release" },
    merge_commit_sha: "merge", head: { sha: "head" } };
  const run = { event: "pull_request", head_sha: "head", conclusion: "success", pull_requests: [] };
  const check = (pulls, runs) => verifyReleaseSource("merge", endpoint => {
    if (endpoint === "commits/merge/pulls") return pulls;
    assert.match(endpoint, /^actions\/workflows\/release\.yml\/runs\?event=pull_request&head_sha=head&/);
    return { workflow_runs: runs };
  });
  assert.equal(check([pr], [run]), 44);
  for (const pulls of [[], [{ ...pr, merged_at: null }], [{ ...pr, base: { ref: "other" } }],
    [{ ...pr, merge_commit_sha: "different" }]]) {
    assert.throws(() => check(pulls, [run]), /merged PR/);
  }
  for (const runs of [[], [{ ...run, head_sha: "stale" }], [{ ...run, event: "push" }],
    [{ ...run, conclusion: null }], [{ ...run, conclusion: "failure" }, run],
    [{ ...run, pull_requests: [{ number: 43 }] }]]) {
    assert.throws(() => check([pr], runs), /checks/);
  }
});

test("GoReleaser preserves notes and assets and marks prereleases correctly", () => {
  const config = read(".goreleaser.yml");
  assert.match(config, /release:\s+prerelease: auto\s+mode: keep-existing\s+replace_existing_artifacts: false/);
  assert.match(config, /name_template: "contract-cli-\{\{ \.Version \}\}-\{\{ \.Os \}\}-\{\{ \.Arch \}\}"/);
  assert.match(config, /checksum:\s+name_template: checksums\.txt/);
  assert.match(config, /goos: windows\s+formats: \[zip\]/);
});

test("local installation checks isolate real user credentials and Skill locations", () => {
  const script = read("tests/release/local-install.sh");
  for (const key of ["HOME", "CODEX_HOME", "CONTRACT_CLI_CONFIG_DIR"]) {
    assert.match(script, new RegExp("export " + key + "="), key);
  }
  assert.match(script, /pwd -P/);
});
