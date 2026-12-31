// A project's autosleep on a preview's Settings tab (T-27): the same value
// as `alm pv autosleep --project P`. Default follows the Settings page.

import { useMutation } from "@tanstack/react-query"
import { toast } from "sonner"
import { Link } from "@/components/app/router"
import { Panel } from "@/components/app/parts"
import { ApiError, apiSend } from "@/lib/api"
import type { Autosleep } from "@/lib/api-types"
import { queryClient, useApi } from "@/lib/query"
import { projectChoices, sleepFor, sleepLabel } from "@/lib/settings"
import { selectClass } from "@/lib/utils"

const path = "/api/autosleep"

export function ProjectAutosleep({ project }: { project: string }) {
  const q = useApi<Autosleep>(path)
  const save = useMutation<Autosleep, ApiError, string>({
    mutationFn: (v) => apiSend<Autosleep>("PUT", `${path}/${encodeURIComponent(project)}`, { sleep_after: v }),
    onSuccess: (a) => {
      queryClient.setQueryData([path], a)
      const now = sleepFor(a, project)
      toast.success(`Autosleep for ${project}: ${sleepLabel(now.value)}${now.own ? "" : " (the default)"}`)
    },
    onError: (e) => {
      toast.error(`Couldn't save: ${e.message}`)
      queryClient.invalidateQueries({ queryKey: [path] })
    },
  })
  const a = q.data
  const now = a ? sleepFor(a, project) : null
  return (
    <Panel className="flex flex-wrap items-center justify-between gap-4 p-6">
      <div className="min-w-0">
        <div id="project-sleep" className="text-xs text-subtle">
          Autosleep for {project}
        </div>
        <div className="mt-1.5 text-sm">
          {q.isError ? (
            <span className="text-red-700 dark:text-red-300">Not known: {q.error.message}</span>
          ) : !now ? (
            <span className="text-muted-foreground">…</span>
          ) : now.own ? (
            <>
              {sleepLabel(now.value)} <span className="text-muted-foreground">· its own</span>
            </>
          ) : (
            <>
              {sleepLabel(now.value)}{" "}
              <span className="text-muted-foreground">
                · the default, from{" "}
                <Link to="/settings" className="link">
                  Settings
                </Link>
              </span>
            </>
          )}
        </div>
      </div>
      {a && (
        <select
          aria-labelledby="project-sleep"
          value={now?.own ? now.value : "default"}
          disabled={save.isPending}
          onChange={(e) => save.mutate(e.target.value)}
          className={selectClass}
        >
          {projectChoices(a, project).map((c) => (
            <option key={c.value} value={c.value}>
              {c.label}
            </option>
          ))}
        </select>
      )}
    </Panel>
  )
}
