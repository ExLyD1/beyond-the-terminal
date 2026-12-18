"use client";

import { useState } from "react";
import type { Project } from "@multica/core/types";
import { useSubmitClientChange } from "@multica/core/projects/mutations";
import { Button } from "@multica/ui/components/ui/button";
import { Textarea } from "@multica/ui/components/ui/textarea";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@multica/ui/components/ui/card";
import { PAGE_GUTTER } from "../../layout/page-header";
import { cn } from "@multica/ui/lib/utils";
import { useT } from "../../i18n";
import { ClientChangeStrip } from "./client-change-strip";

export function ClientRequestCard({
  project,
  readOnly = false,
}: {
  project: Project;
  readOnly?: boolean;
}) {
  const { t } = useT("projects");
  const request = project.client_request?.trim() ?? "";
  const clientName = project.client_name?.trim() ?? "";
  const lastApplied = project.last_applied_change?.trim() ?? "";
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const submit = useSubmitClientChange();

  if (!request) return null;

  const handleSubmit = () => {
    const next = text.trim();
    if (!next || submit.isPending) return;
    void submit.mutateAsync({ id: project.id, text: next }).then(
      () => {
        setText("");
        setOpen(false);
      },
      () => {},
    );
  };

  return (
    <div className={cn("shrink-0 pt-2", PAGE_GUTTER)} data-testid="client-request-card">
      <Card size="sm">
        <CardHeader>
          <CardTitle>{clientName || t(($) => $.client.request)}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-2">
          <p className="text-body">{request}</p>
          {lastApplied ? (
            <p className="text-caption text-muted-foreground">{lastApplied}</p>
          ) : null}
          {!readOnly && !open ? (
            <div>
              <Button type="button" size="sm" onClick={() => setOpen(true)}>
                {t(($) => $.client.change)}
              </Button>
            </div>
          ) : null}
          {!readOnly && open ? (
            <div className="flex flex-col gap-2">
              <Textarea
                aria-label={t(($) => $.client.change)}
                value={text}
                onChange={(event) => setText(event.target.value)}
                disabled={submit.isPending}
              />
              <div>
                <Button
                  type="button"
                  size="sm"
                  disabled={!text.trim() || submit.isPending}
                  aria-busy={submit.isPending}
                  onClick={handleSubmit}
                >
                  {t(($) => $.client.submit)}
                </Button>
              </div>
            </div>
          ) : null}
        </CardContent>
      </Card>
      <ClientChangeStrip projectId={project.id} readOnly={readOnly} />
    </div>
  );
}
