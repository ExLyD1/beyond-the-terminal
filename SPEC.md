# SPEC — Beyond the Terminal: Client-Change-Aware Team Workspace
Imploa AI challenge, Grok Build Hackathon Vienna, 18 Dec 2026. Hard deadline: code frozen 17:45, submitted 17:55 (Vienna).

You (the executing agent) are the orchestrator. Read this whole file before acting. Work phase by phase. After every phase: run the app, verify the phase's acceptance checks, commit `phase N: <title>`, write a 3-line report (done / verified / risks), then continue without asking. Never ask for approval.

---

## 1. Context

### 1.1 Base
This repo is a fork of **Multica** (open-source team workspace for coding agents): Go backend (`server/`), Postgres, Next.js web app (`apps/web/`), shared React views (`packages/views/`), local daemon that runs agent CLIs. Runs locally via `make dev` on `localhost:3001`.

Already done (verify in ≤2 min, don't redo):
- UI simplified: root/post-login goes to the board; landing/onboarding skipped; sidebar trimmed (Docs, Chat, Auto, Help, Inbox header hidden); labels/priority/due date/estimate hidden on cards and create forms. Files: `apps/web/app/[workspaceSlug]/layout.tsx`, `apps/web/app/(auth)/*`, `packages/views/layout/*`, `packages/views/issues/components/board-card.tsx`, `list-row.tsx`, `packages/views/modals/create-issue.tsx`, `quick-create-issue.tsx`.
- A real agent "Grok" (Local Grok CLI runtime) is online and has completed 1 run.

### 1.2 The client: Imploa AI
Freiburg company (also brand "Telefonagent") that builds and operates AI agents (phone, email, documents) for mid-sized DACH businesses. Model: analysis → 4-week pilot → rollout → monthly operation. Team: 4–5 developers + 1 project manager (PM). Each developer works in their own terminal with coding agents.

### 1.3 The problem (from interviews with founder and PM, today)
1. **Requirement drift (biggest pain, confirmed by both).** Clients are non-technical "dreamers"; they can't fully describe what they want and change requirements a lot mid-project. The PM rebuilds tasks by hand and tells devs what's no longer valid, while devs and their agents keep working on outdated scope.
2. **Invisible work / duplication.** A dev runs many terminals and agents in parallel; two devs once built and shipped the same thing twice without knowing. Nobody sees who (and which agent) works on what.
3. They use Atlassian/Trello today but "want more": something of their own, connected to the agents.

### 1.4 Our insight (build around this sentence)
A task board doesn't know *why* a task exists. Ours does: every task is linked to the client request it came from. When the client changes their mind, the system instantly shows which work (and which person + agent) is now outdated, and the PM re-plans with one click.

### 1.5 Official challenge must-haves (all visible in the demo)
1. Every task shows who works on it, with which agent, and status: **up next / in progress / needs input / done**.
2. One view shows every agent, its owner, and what it's doing now.
3. Steer without commands: give an agent a task or answer its question from the UI.
4. Client request, tasks and agent progress in one project.
5. Two or more people on their own laptops see the same state live.
Plus: at least one REAL coding agent connected.

### 1.6 Judging weights
Agent capability 30% · Usefulness & impact 25% · Use of Grok Build 15% · Creativity 15% · Demo & pitch 15%.

---

## 2. Product rules (non-negotiable)
0. **Agents do real work** and report their own status; humans see and steer.
1. **One problem, one demo path** that works 10/10 times.
2. **Minimal UI, understandable to a child.** Show, don't write. No toasts, no modals unless unavoidable, no helper captions, no descriptive paragraphs, no extra buttons. One primary action per screen.
3. Every feature traces back to a pain in 1.3. If not, don't build it.
4. **Smallest possible change to Multica.** Reuse existing models, endpoints, components and realtime (WebSocket) infra. Hide, don't delete. Never break the running app.

### 2.1 UI standard
- Existing Multica design system and components only. No new colors, fonts or libraries.
- Status display names: Backlog/Todo → "Up next", In Progress → "In progress", In Review/Blocked (or a new status only if none fits) → "Needs input", Done → "Done". Prefer renaming labels over adding statuses.
- "Needs input" is visually loud (the one place we use the existing warning/amber color).
- Text budget: section titles ≤ 3 words; buttons ≤ 2 words; reasons ≤ 12 words.

---

## 3. Demo scenario (acceptance test for the whole project)
Two browser windows side by side: A = Lena (PM), B = Sara (dev). (If multi-user login is hard, use two browser profiles with seeded users.)

1. Both open project **"Lindenhof · Email module"**. Top: client request card: *"Incoming tenant emails should be sorted automatically, and replies drafted from our knowledge base."*
2. Board:
   - "Connect the shared mailbox" — Lena · Grok Build · Done
   - "Sort incoming tenant emails" — Tom · Claude Code · In progress
   - "Reply drafts from the knowledge base" — Sara · OpenCode · Needs input (agent question: "Repair requests: write a reply draft, or only forward them to the caretaker?")
   - "Test with 50 real tenant emails" — Lena · Up next
3. Sara answers the agent's question with one click ("Forward only"). Task returns to In progress. Window A updates live.
4. Lena pastes into **Client change**: *"Also notify tenants by SMS when their request is received, and send email summaries only once a month."* → Submit.
5. Within ~5 s the change-impact agent marks affected tasks **Needs input** with a short reason, and shows a proposal: new task "SMS notifications" (suggested owner: Tom).
6. Lena clicks **Replan**. New task appears, assigned; affected tasks show updated scope. Window B updates live, no refresh.
7. The real Grok agent picks up one task and posts progress in it, live.

Pitch line: "Your board knows *why* each task exists. When the client changes their mind, everyone sees what's outdated, and the PM re-plans in one click."

---

## 4. Data model (extend Multica, don't replace)
- **Project**: add `client_name`, `client_request` (text). Use existing project fields if possible, else a nullable column.
- **ClientChange**: `id, project_id, text, created_at, created_by, status (pending|applied|dismissed), proposal (JSON)`.
- **Proposal JSON**:
```json
{
  "summary": "<=15 words",
  "affected": [{"issue_id": "uuid", "reason": "<=12 words"}],
  "new_tasks": [{"title": "string", "suggested_assignee": "member/agent id or name", "reason": "string"}]
}
```
- **Issue**: store the needs-input reason as a system comment (preferred, no migration) or an optional `impact_reason` column.
- Use Multica's existing realtime events so every change appears live everywhere.

## 5. Change-impact agent
- Endpoint (Go server preferred if it fits existing patterns; else Next.js route handler): `POST /api/projects/{id}/client-change` `{text}`.
- LLM input: original client request, change text, open issues (id, title, assignee, status). Output: Proposal JSON only.
- LLM: xAI Grok API (`XAI_API_KEY`, OpenAI-compatible `https://api.x.ai/v1/chat/completions`), current default Grok model, 15 s timeout.
- **Deterministic fallback** on no key / error / bad JSON: keyword rules (e.g. "SMS" → affects tasks with "sort"/"reply"/"email"; propose "SMS notifications" for Tom). The demo must never fail.
- On result: mark affected issues Needs input + reason; save ClientChange (pending) with proposal; emit realtime event.
- **Replan**: `POST /api/client-changes/{id}/apply` → create new issues with suggested assignees; move affected issues back to In progress with a scope note; mark change applied; emit realtime event. "Dismiss" marks dismissed and restores statuses.

## 6. UI additions (only these)
1. **Client request card** at top of the project board: client name + request text; below it, last applied change (one line).
2. **Client change**: a single button in the card that expands to one textarea + "Submit".
3. **Proposal strip** (only when a pending change exists): summary, affected tasks with reasons, proposed new tasks, one **Replan** button + small "Dismiss" link.
4. Task card in Needs input: reason under the title (≤12 words).
5. **Agents view**: reuse Multica's agents list; ensure owner + current task + live status; make it reachable from the trimmed sidebar.

---

## 7. Phases (time-boxed; if a phase overruns, ship the simplest working version and move on)

### Phase 2 — Seed demo data (until 16:15)
- Idempotent seed (`make seed-demo`): members Lena (PM), Tom, Sara; agents labelled Grok Build, Claude Code, OpenCode (mock, owned accordingly) + the real Grok agent; project "Lindenhof · Email module" with client request; 4 issues per §3; one open agent question on Sara's task.
- Accept: board shows exactly the §3 state after seeding a fresh DB.

### Phase 3 — Client request card + Client change input (until 16:35)
- §6.1–6.2, data per §4.
- Accept: card visible; submitting creates a pending ClientChange visible in both browsers.

### Phase 4 — Change-impact agent (until 17:00)
- §5 endpoint + LLM + fallback; §6.3 proposal strip; §6.4 reasons on cards.
- Accept: the §3 change text yields ≥1 affected task with reason and the "SMS notifications" proposal, with and without `XAI_API_KEY`.

### Phase 5 — Replan + live (until 17:15)
- Accept: Replan in browser A updates browser B without refresh; new task assigned; change marked applied.

### Phase 6 — Real agent in the story (until 17:30)
- Assign a demo task to the real Grok agent; it picks it up and posts progress live. Agents view shows owner, current task, status.
- Accept: progress visible in the task within 2 min.

### Phase 7 — Rehearse, README, push (until 17:45)
- Run §3 end to end twice from a fresh seed; fix only breakages.
- README top: problem (§1.3), insight (§1.4), demo steps, run (`make dev`, `make seed-demo`), credits ("Built on Multica, open source"), note that it was built with Grok Build.
- Commit and push.

## 8. Out of scope
Integrations (Slack, Telegram, email ingest), billing, settings, docs, chat, automations, multiple workspaces, auth changes, mobile, i18n, refactors, tests beyond the acceptance checks.

## 9. Rules of engagement
- Minimal diffs. Reuse before writing.
- After each phase `make dev` still starts and the board loads.
- Blocked >10 min on infra (DB, migrations, realtime)? Take the simplest workaround (existing field, 2 s polling) and note it in the report.
- Report after each phase: `Phase N — done: … | verified: … | risks: …`
