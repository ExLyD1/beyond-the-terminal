# Ripplan

Client-change-aware team workspace. Hackathon demo for Imploa AI (Telefonagent), Freiburg. Built with Grok Build.

## Problem

From interviews with the founder and PM:

- **Requirement drift.** Clients change scope mid-project. The PM rebuilds tasks by hand while people and agents keep working on outdated work.
- **Invisible or duplicated work.** Devs run many terminals and agents in parallel. Two people once shipped the same thing twice.
- **They want their own tool**, connected to the agents they already use.

## Insight

A task board doesn't know why a task exists. Ours does: every task is linked to the client request it came from. When the client changes their mind, the system instantly shows which work (and which person + agent) is now outdated, and the PM re-plans with one click.

## Run

```bash
make dev
make seed-demo
```

`make dev` starts the local app (this checkout uses frontend port 3001). `make seed-demo` loads the Lindenhof demo and resets it to the starting board: members Lena (PM), Tom, and Sara; agents Grok Build, Claude Code, and OpenCode; project **Lindenhof · Email module** with the client request and four tasks. After login, open that project from the sidebar.

## Demo

Two browser windows: A = Lena (PM), B = Sara (dev). Two tabs of the same login also work if separate sessions are awkward.

1. Both open **Lindenhof · Email module**. Client request: *Incoming tenant emails should be sorted automatically, and replies drafted from our knowledge base.*
2. Board:
   - Connect the shared mailbox — Lena · Grok Build · Done
   - Sort incoming tenant emails — Tom · Claude Code · In progress
   - Reply drafts from the knowledge base — Sara · OpenCode · Needs input (agent question: *Repair requests: write a reply draft, or only forward them to the caretaker?*)
   - Test with 50 real tenant emails — Lena · Up next
3. Open Sara's task and answer the agent's question with one click (**Forward only**). The task returns to In progress. Window A updates live.
4. Lena pastes into **Client change**: *Also notify tenants by SMS when their request is received, and send email summaries only once a month.* Then Submit.
5. Within a few seconds, affected tasks move to Needs input with a short reason. A proposal appears: new task **SMS notifications** (suggested owner: Tom).
6. Lena clicks **Replan**. The new task appears, assigned. Affected tasks show updated scope. Window B updates live, no refresh.
7. Open **Test with 50 real tenant emails**, assign **Grok Build**, and confirm. Keep the local daemon running. The real Grok agent picks up the task and posts progress in it, live.

Pitch: Your board knows *why* each task exists. When the client changes their mind, everyone sees what's outdated, and the PM re-plans in one click.
