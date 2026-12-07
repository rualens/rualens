// CLA check of RuaLens pull requests, run by .github/workflows/cla.yml from the default branch only:
// it never checks out or runs the code of a pull request.
//
// - On workflow_run (CI started for a pull request) and on a "recheck" comment, it sets the `cla`
//   commit status of the pull request's head: success when every commit author signed the CLA or is
//   in the allowlist, failure otherwise, with a comment that says how to sign.
// - On the comment SIGN_PHRASE, it records the commenter's signature in SIGNATURES_PATH on the
//   SIGNATURES_BRANCH of SIGNATURES_REPO, then checks again.
//
// Environment: GITHUB_TOKEN (statuses and comments on GITHUB_REPOSITORY), SIGNATURES_TOKEN (contents
// write on SIGNATURES_REPO; defaults to GITHUB_TOKEN), GITHUB_EVENT_NAME, GITHUB_EVENT_PATH, and
// DRY_RUN=1 to print the writes instead of making them.

import { readFileSync } from 'node:fs';

const repo = process.env.GITHUB_REPOSITORY;
const token = process.env.GITHUB_TOKEN;
const signaturesRepo = process.env.SIGNATURES_REPO || repo;
const signaturesToken = process.env.SIGNATURES_TOKEN || token;
const signaturesBranch = process.env.SIGNATURES_BRANCH || 'cla-signatures';
const signaturesPath = process.env.SIGNATURES_PATH || 'signatures/v1/cla.json';
const claURL = process.env.CLA_URL || 'https://github.com/rualens/rualens/blob/main/CLA.md';
const allowlist = new Set((process.env.CLA_ALLOWLIST || '').split(',').map((s) => s.trim().toLowerCase()).filter(Boolean));
const dryRun = process.env.DRY_RUN === '1';

export const SIGN_PHRASE = 'I have read the CLA Document and I hereby sign the CLA';
const RECHECK = 'recheck';
const MARKER = '<!-- rualens-cla -->';

async function api(method, path, { body, auth = token, allow404 = false } = {}) {
  const res = await fetch(`https://api.github.com${path}`, {
    method,
    headers: {
      Accept: 'application/vnd.github+json',
      Authorization: `Bearer ${auth}`,
      'User-Agent': 'rualens-cla',
      'X-GitHub-Api-Version': '2022-11-28',
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (allow404 && res.status === 404) return null;
  if (!res.ok) {
    const error = new Error(`${method} ${path}: ${res.status} ${await res.text()}`);
    error.status = res.status;
    throw error;
  }
  return res.status === 204 ? null : res.json();
}

async function write(method, path, body, auth) {
  if (dryRun) {
    console.log(`[dry run] ${method} ${path}`, JSON.stringify(body));
    return null;
  }
  return api(method, path, { body, auth });
}

// The pull request a CI run belongs to. pull_requests is empty for pull requests from forks, so they
// are found from the head branch and commit.
async function pullFromRun(run) {
  if (run.event !== 'pull_request') return null;
  if (run.pull_requests?.length) return run.pull_requests[0].number;
  const owner = run.head_repository?.owner?.login;
  if (!owner) return null;
  const pulls = await api('GET', `/repos/${repo}/pulls?state=open&head=${encodeURIComponent(`${owner}:${run.head_branch}`)}`);
  return pulls.find((p) => p.head.sha === run.head_sha)?.number ?? null;
}

async function readSignatures() {
  const file = await api('GET', `/repos/${signaturesRepo}/contents/${signaturesPath}?ref=${signaturesBranch}`, { auth: signaturesToken });
  return { sha: file.sha, data: JSON.parse(Buffer.from(file.content, 'base64').toString('utf8')) };
}

// Records the signature of the comment's author, unless they already signed or are in the allowlist.
async function sign(comment, number) {
  const user = comment.user;
  if (allowlist.has(user.login.toLowerCase())) return;
  for (let attempt = 0; attempt < 3; attempt++) {
    const { sha, data } = await readSignatures();
    if (data.signedContributors.some((s) => s.id === user.id)) return;
    data.signedContributors.push({
      name: user.login,
      id: user.id,
      comment_id: comment.id,
      created_at: comment.created_at,
      repoId: Number(process.env.GITHUB_REPOSITORY_ID) || undefined,
      pullRequestNo: number,
    });
    const content = Buffer.from(`${JSON.stringify(data, null, 2)}\n`).toString('base64');
    try {
      await write('PUT', `/repos/${signaturesRepo}/contents/${signaturesPath}`, {
        message: `@${user.login} has signed the CLA in ${repo}#${number}`,
        content,
        sha,
        branch: signaturesBranch,
      }, signaturesToken);
      console.log(`Recorded the signature of @${user.login}.`);
      return;
    } catch (error) {
      // Another signature was written in the meantime: read the file again.
      if (error.status !== 409) throw error;
    }
  }
  throw new Error('could not record the signature: the signatures file kept changing');
}

async function commitAuthors(number) {
  const users = new Map();
  const unlinked = [];
  for (let page = 1; page <= 3; page++) {
    const commits = await api('GET', `/repos/${repo}/pulls/${number}/commits?per_page=100&page=${page}`);
    for (const c of commits) {
      if (c.author?.login) users.set(c.author.id, c.author);
      else unlinked.push({ sha: c.sha.slice(0, 7), email: c.commit.author?.email ?? 'unknown' });
    }
    if (commits.length < 100) break;
  }
  return { users: [...users.values()], unlinked };
}

async function upsertComment(number, body, ok) {
  const comments = await api('GET', `/repos/${repo}/issues/${number}/comments?per_page=100`);
  const mine = comments.find((c) => c.body?.startsWith(MARKER));
  if (mine) {
    if (mine.body !== body) await write('PATCH', `/repos/${repo}/issues/comments/${mine.id}`, { body });
  } else if (!ok) {
    // A pull request whose authors all signed gets no comment.
    await write('POST', `/repos/${repo}/issues/${number}/comments`, { body });
  }
}

async function check(number) {
  const pull = await api('GET', `/repos/${repo}/pulls/${number}`);
  if (pull.state !== 'open') return;
  const { data } = await readSignatures();
  const signed = new Set(data.signedContributors.map((s) => s.id));
  const { users, unlinked } = await commitAuthors(number);
  const missing = users.filter((u) => !signed.has(u.id) && !allowlist.has(u.login.toLowerCase()));
  const ok = missing.length === 0 && unlinked.length === 0;

  await write('POST', `/repos/${repo}/statuses/${pull.head.sha}`, {
    state: ok ? 'success' : 'failure',
    context: 'cla',
    description: ok ? 'All commit authors have signed the CLA.' : 'Commit authors have not signed the CLA.',
    target_url: claURL,
  });

  let body;
  if (ok) {
    body = `${MARKER}\nAll commit authors have signed the [Contributor License Agreement](${claURL}). Thank you!`;
  } else {
    const lines = [`${MARKER}`, `Thank you for your pull request. Before it can be merged, every commit author needs to sign the [Contributor License Agreement](${claURL}), once for all their contributions.`];
    if (missing.length) {
      lines.push('', `${missing.map((u) => `@${u.login}`).join(', ')}: read the agreement, then post this comment:`, '', '```', SIGN_PHRASE, '```');
    }
    if (unlinked.length) {
      lines.push('', 'These commits have an author email that is not linked to a GitHub account, so their author cannot be identified. Add the email to your GitHub account, or amend the commits with an email of your account:', '');
      for (const c of unlinked) lines.push(`- ${c.sha} (${c.email})`);
    }
    lines.push('', `Post \`${RECHECK}\` to check again.`);
    body = lines.join('\n');
  }
  await upsertComment(number, body, ok);
  console.log(ok ? `#${number}: every author signed.` : `#${number}: missing ${missing.map((u) => u.login).join(', ') || '-'}; unlinked ${unlinked.length}.`);
}

const event = JSON.parse(readFileSync(process.env.GITHUB_EVENT_PATH, 'utf8'));
const name = process.env.GITHUB_EVENT_NAME;

if (name === 'workflow_run') {
  const number = await pullFromRun(event.workflow_run);
  if (number) await check(number);
  else console.log('Not a run for an open pull request.');
} else if (name === 'issue_comment') {
  const text = event.comment.body.trim();
  if (!event.issue.pull_request || (text !== SIGN_PHRASE && text !== RECHECK)) process.exit(0);
  if (text === SIGN_PHRASE) await sign(event.comment, event.issue.number);
  await check(event.issue.number);
} else {
  throw new Error(`unexpected event ${name}`);
}
