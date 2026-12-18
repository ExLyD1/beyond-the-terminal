-- Idempotent Lindenhof demo seed (make seed-demo).
--
-- Phase 3 reads the client from project.client_name and project.client_request.
-- An issue's agent is issue.metadata -> demo_agent_id (uuid text). No key means
-- no agent. Status keys: todo = Up next, in_progress = In progress,
-- blocked = Needs input, done = Done.
-- The real Grok runtime agent is relabelled "Grok Build" only when Lena owns it.
-- Otherwise that agent is left alone and a mock "Grok Build" is added.

BEGIN;

DO $$
DECLARE
  ws uuid;
  lena uuid;
  tom uuid;
  sara uuid;
  real_grok uuid;
  grok_build uuid;
  claude uuid;
  opencode uuid;
  proj uuid;
  demo_issue_id uuid;
  n int;
  qid uuid;
  rec record;
  question_payload jsonb;
  request_text text := 'Incoming tenant emails should be sorted automatically, and replies drafted from our knowledge base.';
  question_text text := 'Repair requests: write a reply draft, or only forward them to the caretaker?';
BEGIN
  SELECT w.id INTO ws
  FROM workspace w
  WHERE w.deletion_pending_at IS NULL
  ORDER BY (
    EXISTS (
      SELECT 1 FROM agent a
      JOIN agent_runtime r ON r.id = a.runtime_id
      WHERE a.workspace_id = w.id AND a.archived_at IS NULL AND r.provider = 'grok'
    )
  ) DESC, w.created_at ASC
  LIMIT 1;

  IF ws IS NULL THEN
    INSERT INTO workspace (name, slug, issue_prefix)
    VALUES ('Lindenhof', 'lindenhof', 'LIN')
    RETURNING id INTO ws;

    INSERT INTO issue_status (workspace_id, key, name, description, category, color, is_system, position, parks_agent)
    VALUES
      (ws, 'backlog', 'Backlog', 'Unstarted. Assigning an agent or squad here starts work right away.', 'unstarted', '#6b7280', TRUE, 0, FALSE),
      (ws, 'todo', 'Todo', 'Queued for work. Moving an issue here starts the assigned agent.', 'unstarted', '#6b7280', TRUE, 0, FALSE),
      (ws, 'in_progress', 'In Progress', 'Actively being worked on.', 'started', '#f59e0b', TRUE, 0, FALSE),
      (ws, 'in_review', 'In Review', 'Work delivered, waiting on human review. Finalizes the autopilot run.', 'started', '#22c55e', TRUE, 0, FALSE),
      (ws, 'done', 'Done', 'Completed.', 'done', '#3b82f6', TRUE, 0, FALSE),
      (ws, 'blocked', 'Blocked', 'Stalled on an external dependency.', 'started', '#ef4444', TRUE, 0, FALSE),
      (ws, 'cancelled', 'Cancelled', 'Decided not to do.', 'closed', '#6b7280', TRUE, 0, FALSE)
    ON CONFLICT DO NOTHING;
  END IF;

  SELECT u.id INTO lena
  FROM "user" u
  WHERE u.email = 'lena@lindenhof.example' AND u.deleted_at IS NULL;

  IF lena IS NULL THEN
    SELECT u.id INTO lena
    FROM "user" u
    JOIN member m ON m.user_id = u.id AND m.workspace_id = ws AND m.role = 'owner'
    WHERE u.deleted_at IS NULL
      AND (
        u.email = 'you@example.com'
        OR u.name = 'Lena'
        OR EXISTS (
          SELECT 1 FROM agent a
          JOIN agent_runtime r ON r.id = a.runtime_id
          WHERE a.workspace_id = ws AND a.owner_id = u.id AND a.archived_at IS NULL AND r.provider = 'grok'
        )
      )
    ORDER BY u.created_at
    LIMIT 1;
  END IF;

  IF lena IS NULL THEN
    INSERT INTO "user" (name, email, onboarded_at)
    VALUES ('Lena', 'lena@lindenhof.example', now())
    RETURNING id INTO lena;
  ELSE
    UPDATE "user" SET name = 'Lena', updated_at = now() WHERE id = lena AND name IS DISTINCT FROM 'Lena';
  END IF;

  INSERT INTO "user" (name, email, onboarded_at)
  VALUES ('Tom', 'tom@lindenhof.example', now())
  ON CONFLICT (email) DO UPDATE SET name = EXCLUDED.name, updated_at = now()
  RETURNING id INTO tom;

  INSERT INTO "user" (name, email, onboarded_at)
  VALUES ('Sara', 'sara@lindenhof.example', now())
  ON CONFLICT (email) DO UPDATE SET name = EXCLUDED.name, updated_at = now()
  RETURNING id INTO sara;

  INSERT INTO member (workspace_id, user_id, role)
  VALUES (ws, lena, 'owner')
  ON CONFLICT (workspace_id, user_id) DO NOTHING;

  INSERT INTO member (workspace_id, user_id, role)
  VALUES (ws, tom, 'member'), (ws, sara, 'member')
  ON CONFLICT (workspace_id, user_id) DO NOTHING;

  SELECT a.id INTO real_grok
  FROM agent a
  JOIN agent_runtime r ON r.id = a.runtime_id
  WHERE a.workspace_id = ws
    AND a.archived_at IS NULL
    AND a.owner_id = lena
    AND r.provider = 'grok'
  ORDER BY a.created_at
  LIMIT 1;

  IF real_grok IS NOT NULL THEN
    UPDATE agent
    SET name = 'Grok Build', updated_at = now()
    WHERE id = real_grok AND name IS DISTINCT FROM 'Grok Build';
    grok_build := real_grok;
  ELSE
    SELECT a.id INTO grok_build
    FROM agent a
    WHERE a.workspace_id = ws AND a.name = 'Grok Build' AND a.archived_at IS NULL
    LIMIT 1;
    IF grok_build IS NULL THEN
      INSERT INTO agent (workspace_id, name, description, runtime_mode, visibility, status, owner_id)
      VALUES (ws, 'Grok Build', 'Mock agent for the Lindenhof demo.', 'local', 'workspace', 'offline', lena)
      RETURNING id INTO grok_build;
    END IF;
  END IF;

  SELECT a.id INTO claude
  FROM agent a
  WHERE a.workspace_id = ws AND a.name = 'Claude Code' AND a.archived_at IS NULL
  LIMIT 1;
  IF claude IS NULL THEN
    INSERT INTO agent (workspace_id, name, description, runtime_mode, visibility, status, owner_id)
    VALUES (ws, 'Claude Code', 'Mock agent for the Lindenhof demo.', 'local', 'workspace', 'offline', tom)
    RETURNING id INTO claude;
  ELSE
    UPDATE agent SET owner_id = tom, updated_at = now() WHERE id = claude AND owner_id IS DISTINCT FROM tom;
  END IF;

  SELECT a.id INTO opencode
  FROM agent a
  WHERE a.workspace_id = ws AND a.name = 'OpenCode' AND a.archived_at IS NULL
  LIMIT 1;
  IF opencode IS NULL THEN
    INSERT INTO agent (workspace_id, name, description, runtime_mode, visibility, status, owner_id)
    VALUES (ws, 'OpenCode', 'Mock agent for the Lindenhof demo.', 'local', 'workspace', 'offline', sara)
    RETURNING id INTO opencode;
  ELSE
    UPDATE agent SET owner_id = sara, updated_at = now() WHERE id = opencode AND owner_id IS DISTINCT FROM sara;
  END IF;

  SELECT p.id INTO proj
  FROM project p
  WHERE p.workspace_id = ws AND p.title = 'Lindenhof · Email module' AND p.archived_at IS NULL
  ORDER BY p.created_at
  LIMIT 1;

  IF proj IS NULL THEN
    INSERT INTO project (
      workspace_id, title, status, lead_type, lead_id, creator_type, creator_id,
      visibility, client_name, client_request
    )
    VALUES (
      ws, 'Lindenhof · Email module', 'in_progress', 'member', lena, 'member', lena,
      'workspace', 'Lindenhof', request_text
    )
    RETURNING id INTO proj;
  ELSE
    UPDATE project
    SET status = 'in_progress',
        lead_type = 'member',
        lead_id = lena,
        client_name = 'Lindenhof',
        client_request = request_text,
        updated_at = now()
    WHERE id = proj;
  END IF;

  -- Starter and smoke-test issues stay in the database but leave the default
  -- board (cancelled is hidden) so the demo board is the four issues below.
  UPDATE issue
  SET status = 'cancelled', updated_at = now()
  WHERE workspace_id = ws
    AND title IN ('Connect a runtime to start with Mika', 'Daemon smoke test')
    AND status IS DISTINCT FROM 'cancelled';

  CREATE TEMP TABLE demo_issue (
    title text PRIMARY KEY,
    status text NOT NULL,
    assignee uuid NOT NULL,
    agent uuid,
    position float8 NOT NULL
  ) ON COMMIT DROP;

  INSERT INTO demo_issue (title, status, assignee, agent, position) VALUES
    ('Connect the shared mailbox', 'done', lena, grok_build, 1),
    ('Sort incoming tenant emails', 'in_progress', tom, claude, 2),
    ('Reply drafts from the knowledge base', 'blocked', sara, opencode, 3),
    ('Test with 50 real tenant emails', 'todo', lena, NULL, 4),
    ('Map mailbox folders', 'todo', lena, NULL, 5),
    ('Draft tenant FAQ replies', 'in_progress', sara, opencode, 6),
    ('Confirm SMS sender ID', 'blocked', tom, claude, 7),
    ('Archive old mailbox rules', 'done', tom, claude, 8);

  -- Extra issues from a previous Replan (for example "SMS notifications")
  -- leave the default board so a fresh seed is the demo issues below.
  UPDATE issue
  SET status = 'cancelled', updated_at = now()
  WHERE workspace_id = ws
    AND project_id = proj
    AND title NOT IN (
      'Connect the shared mailbox',
      'Sort incoming tenant emails',
      'Reply drafts from the knowledge base',
      'Test with 50 real tenant emails',
      'Map mailbox folders',
      'Draft tenant FAQ replies',
      'Confirm SMS sender ID',
      'Archive old mailbox rules'
    )
    AND status IS DISTINCT FROM 'cancelled';

  DELETE FROM client_change
  WHERE workspace_id = ws AND project_id = proj;

  FOR rec IN SELECT * FROM demo_issue ORDER BY position LOOP
    SELECT i.id INTO demo_issue_id
    FROM issue i
    WHERE i.workspace_id = ws AND i.title = rec.title
    ORDER BY i.created_at
    LIMIT 1;

    IF demo_issue_id IS NULL THEN
      UPDATE workspace
      SET issue_counter = GREATEST(issue_counter, COALESCE((SELECT MAX(number) FROM issue WHERE workspace_id = ws), 0)) + 1
      WHERE id = ws
      RETURNING issue_counter INTO n;

      INSERT INTO issue (
        workspace_id, number, title, status, priority, assignee_type, assignee_id,
        creator_type, creator_id, project_id, position, metadata
      )
      VALUES (
        ws, n, rec.title, rec.status, 'none', 'member', rec.assignee,
        'member', lena, proj, rec.position,
        CASE
          WHEN rec.agent IS NULL THEN '{}'::jsonb
          ELSE jsonb_build_object('demo_agent_id', rec.agent::text)
        END
      )
      RETURNING id INTO demo_issue_id;

      IF rec.title = 'Test with 50 real tenant emails' THEN
        UPDATE issue
        SET description = 'Post a short progress note on this task. Do not wait for a mailbox export.'
        WHERE id = demo_issue_id;
      END IF;
    ELSE
      UPDATE issue
      SET status = rec.status,
          assignee_type = 'member',
          assignee_id = rec.assignee,
          project_id = proj,
          position = rec.position,
          description = CASE
            WHEN rec.title = 'Test with 50 real tenant emails' THEN
              'Post a short progress note on this task. Do not wait for a mailbox export.'
            ELSE description
          END,
          metadata = (
            CASE
              WHEN rec.agent IS NULL THEN metadata - 'demo_agent_id'
              ELSE jsonb_set(metadata, '{demo_agent_id}', to_jsonb(rec.agent::text), true)
            END
          ) - 'impact_reason' - 'scope_note',
          updated_at = now()
      WHERE id = demo_issue_id;
    END IF;
  END LOOP;

  SELECT i.id INTO demo_issue_id
  FROM issue i
  WHERE i.workspace_id = ws AND i.title = 'Reply drafts from the knowledge base'
  ORDER BY i.created_at
  LIMIT 1;

  question_payload := jsonb_build_object(
    'text', question_text,
    'questions', jsonb_build_array(
      jsonb_build_object(
        'id', 'repair',
        'type', 'single',
        'title', question_text,
        'allow_other', false,
        'options', jsonb_build_array(
          jsonb_build_object('id', 'draft', 'label', 'Write a reply draft'),
          jsonb_build_object('id', 'forward', 'label', 'Forward only')
        )
      )
    )
  );

  SELECT c.id INTO qid
  FROM comment c
  WHERE c.issue_id = demo_issue_id AND c.question IS NOT NULL AND c.deleted_at IS NULL
  ORDER BY c.created_at
  LIMIT 1;

  IF qid IS NULL THEN
    INSERT INTO comment (issue_id, workspace_id, author_type, author_id, content, type, question)
    VALUES (demo_issue_id, ws, 'agent', opencode, question_text, 'comment', question_payload)
    RETURNING id INTO qid;
  ELSE
    UPDATE comment
    SET author_type = 'agent',
        author_id = opencode,
        content = question_text,
        question = question_payload,
        question_answer = NULL,
        question_answered_at = NULL,
        question_answer_comment_id = NULL,
        deleted_at = NULL,
        updated_at = now()
    WHERE id = qid;
  END IF;

  -- Hide leftover answers and impact comments so the open question is the
  -- only comment on Sara's task after a fresh seed.
  UPDATE comment
  SET deleted_at = now(), updated_at = now()
  WHERE issue_id = demo_issue_id
    AND id IS DISTINCT FROM qid
    AND deleted_at IS NULL;

  -- Agent progress notes on the extra Lindenhof tasks. Idempotent by issue
  -- title + exact comment text.
  CREATE TEMP TABLE demo_progress (
    title text NOT NULL,
    agent uuid NOT NULL,
    content text NOT NULL
  ) ON COMMIT DROP;

  INSERT INTO demo_progress (title, agent, content) VALUES
    ('Connect the shared mailbox', grok_build, 'Shared mailbox is connected and receiving tenant mail.'),
    ('Sort incoming tenant emails', claude, 'Sorting rules now cover repair, rent, and noise emails.'),
    ('Draft tenant FAQ replies', opencode, 'Drafted replies for rent receipts and visiting hours.'),
    ('Confirm SMS sender ID', claude, 'Need the registered SMS sender ID from the caretaker office.'),
    ('Archive old mailbox rules', claude, 'Old mailbox rules are archived. New sorting rules stay in place.');

  FOR rec IN SELECT * FROM demo_progress LOOP
    SELECT i.id INTO demo_issue_id
    FROM issue i
    WHERE i.workspace_id = ws AND i.title = rec.title
    ORDER BY i.created_at
    LIMIT 1;

    IF demo_issue_id IS NULL THEN
      CONTINUE;
    END IF;

    SELECT c.id INTO qid
    FROM comment c
    WHERE c.issue_id = demo_issue_id
      AND c.content = rec.content
      AND c.deleted_at IS NULL
    ORDER BY c.created_at
    LIMIT 1;

    IF qid IS NULL THEN
      INSERT INTO comment (issue_id, workspace_id, author_type, author_id, content, type)
      VALUES (demo_issue_id, ws, 'agent', rec.agent, rec.content, 'comment');
    ELSE
      UPDATE comment
      SET author_type = 'agent',
          author_id = rec.agent,
          deleted_at = NULL,
          updated_at = now()
      WHERE id = qid;
    END IF;
  END LOOP;

  -- Drop leftover demo-run comments so a fresh seed restores the starting board.
  UPDATE comment c
  SET deleted_at = now(), updated_at = now()
  FROM issue i
  WHERE c.issue_id = i.id
    AND i.workspace_id = ws
    AND i.project_id = proj
    AND i.title IN (SELECT title FROM demo_issue)
    AND c.deleted_at IS NULL
    AND NOT (
      i.title = 'Reply drafts from the knowledge base'
      AND c.question IS NOT NULL
    )
    AND NOT EXISTS (
      SELECT 1 FROM demo_progress p
      WHERE p.title = i.title AND p.content = c.content
    );
END $$;

COMMIT;
