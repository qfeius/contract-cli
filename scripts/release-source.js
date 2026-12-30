"use strict";

const { execFileSync } = require("node:child_process");

function verifyReleaseSource(commit, api) {
  const pr = api(`commits/${commit}/pulls`).find(p =>
    p.merged_at && p.base.ref === "release" && p.merge_commit_sha === commit
  );
  if (!pr) throw new Error("Expected the result of a merged PR targeting release");

  // Actions records PR runs against the head SHA, not the final merge commit.
  // For fork PRs GitHub can return an empty pull_requests array.
  const head = pr.head.sha;
  const { workflow_runs: [run] } = api(
    `actions/workflows/release.yml/runs?event=pull_request&head_sha=${head}&per_page=1`
  );
  if (run?.event !== "pull_request" || run.head_sha !== head || run.conclusion !== "success" ||
      (run.pull_requests.length && !run.pull_requests.some(p => p.number === pr.number))) {
    throw new Error(`PR #${pr.number} requires successful release checks for ${head}`);
  }
  return pr.number;
}

if (require.main === module) {
  try {
    const commit = execFileSync("git", ["rev-parse", "HEAD"], { encoding: "utf8" }).trim();
    console.log(`Verifying release source for ${commit}`);
    const number = verifyReleaseSource(commit, endpoint => {
      const path = `repos/${process.env.GITHUB_REPOSITORY}/${endpoint}`;
      return JSON.parse(execFileSync("gh", ["api", path], { encoding: "utf8" }));
    });
    console.log(`Verified release PR #${number} and its checks`);
  } catch (error) {
    console.error(`Release source rejected: ${error.message}`);
    process.exitCode = 1;
  }
}

module.exports = { verifyReleaseSource };
