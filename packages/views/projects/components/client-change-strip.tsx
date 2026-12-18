"use client";

import { useQuery } from "@tanstack/react-query";
import { pendingClientChangeOptions } from "@multica/core/projects/queries";
import { useApplyClientChange, useDismissClientChange } from "@multica/core/projects/mutations";
import { issueListOptions } from "@multica/core/issues/queries";
import { useWorkspaceId } from "@multica/core/hooks";
import { Button } from "@multica/ui/components/ui/button";
import { useT } from "../../i18n";

export function ClientChangeStrip({
  projectId,
  readOnly = false,
}: {
  projectId: string;
  readOnly?: boolean;
}) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const { data: change } = useQuery(pendingClientChangeOptions(wsId, projectId));
  const { data: issues = [] } = useQuery(issueListOptions(wsId));
  const apply = useApplyClientChange();
  const dismiss = useDismissClientChange();

  if (!change?.id) return null;

  const titles = new Map(issues.map((issue) => [issue.id, issue.title]));
  const proposal = change.proposal;

  return (
    <div className="shrink-0 pt-2" data-testid="client-change-strip">
      <div className="rounded-lg border border-surface-border bg-card px-3 py-2">
        {proposal.summary ? (
          <p className="text-body">{proposal.summary}</p>
        ) : null}
        {proposal.affected.length > 0 ? (
          <ul className="mt-2 flex flex-col gap-1">
            {proposal.affected.map((item) => (
              <li key={item.issue_id} className="text-caption">
                <span className="text-foreground">{titles.get(item.issue_id) ?? item.issue_id}</span>
                {item.reason ? (
                  <span className="text-muted-foreground"> · {item.reason}</span>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
        {proposal.new_tasks.length > 0 ? (
          <ul className="mt-2 flex flex-col gap-1">
            {proposal.new_tasks.map((task) => (
              <li key={task.title} className="text-caption text-foreground">
                {task.title}
                {task.suggested_assignee ? (
                  <span className="text-muted-foreground"> · {task.suggested_assignee}</span>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
        {!readOnly ? (
          <div className="mt-2 flex items-center gap-2">
            <Button
              type="button"
              size="sm"
              disabled={apply.isPending || dismiss.isPending}
              onClick={() => apply.mutate({ changeId: change.id, projectId })}
            >
              {t(($) => $.client.replan)}
            </Button>
            <button
              type="button"
              className="text-caption text-muted-foreground hover:text-foreground"
              disabled={apply.isPending || dismiss.isPending}
              onClick={() => dismiss.mutate({ changeId: change.id, projectId })}
            >
              {t(($) => $.client.dismiss)}
            </button>
          </div>
        ) : null}
      </div>
    </div>
  );
}
