import { Copy, Trash2 } from "lucide-react"
import { toast } from "sonner"
import { DataTable, RowHead, Td, Th } from "@/components/app/data-table"
import { Facts, IconButton, PageHeader, Panel, Pill, RefPill, Section, type Fact } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { Skeleton } from "@/components/ui/skeleton"
import { pagePath } from "@/lib/api"
import { since } from "@/lib/preview-page"
import { useApi } from "@/lib/query"
import { sharedServicePath } from "@/lib/shared"
import { kindWord, orphan, removalWord, sizeText, type Store, type StoreList } from "@/lib/stores"

/** Mockup (T-11): one store, who it belongs to, where it lives, and what
 * removing its preview with data does to it. */
export default function StorePage({ id }: { id: string }) {
  const list = useApi<StoreList>("/api/data")
  const s = list.data?.stores.find((x) => x.id === id)
  const crumbs = [{ label: "Data", to: "/data" }]
  if (list.isPending) return <Skeleton className="h-64 rounded-[14px]" />
  if (!s)
    return (
      <>
        <PageHeader title="No such store" crumbs={crumbs} />
        <p className="-mt-5 px-1 text-sm text-muted-foreground">{list.isError ? list.error.message : "It may have been deleted."}</p>
      </>
    )
  const siblings = (list.data?.stores ?? []).filter((x) => x.id !== s.id && x.owner && x.owner === s.owner)
  const facts: Fact[] = [
    { label: "Kind", value: kindWord[s.kind] },
    {
      label: "Belongs to",
      value: s.owner ? (
        <Link to={pagePath(s.owner)} className="link">
          {s.owner}
        </Link>
      ) : (
        <span className="text-muted-foreground">nobody{s.owner_gone ? ` (was ${s.owner_gone})` : ""}</span>
      ),
    },
    {
      label: "Lives in",
      value: s.in ? (
        <span>
          {s.in.service} on{" "}
          <Link to={sharedServicePath(s.in.provider, s.in.service)} className="link">
            {s.in.provider}
          </Link>
        </span>
      ) : (
        "Docker"
      ),
    },
    { label: "Size", value: sizeText(s.size), mono: true },
    ...(s.created ? [{ label: "Made", value: since(s.created) === "just now" ? "just now" : `${since(s.created)} ago` }] : []),
  ]
  return (
    <>
      <PageHeader
        crumbs={crumbs}
        title={<span className="font-mono text-[24px]">{s.name}</span>}
        pill={orphan(s) ? <Pill tone="warn">Nobody's</Pill> : undefined}
        actions={
          <>
            <IconButton
              label="Copy its name"
              onClick={() => {
                void navigator.clipboard?.writeText(s.name)
                toast.success("Copied")
              }}
            >
              <Copy />
            </IconButton>
            <IconButton label="Delete it" disabledWhy="Mockup: deleting comes with the real page (T-12)">
              <Trash2 />
            </IconButton>
          </>
        }
      />
      <Facts facts={facts} />
      <Section title="If its preview is removed with data">
        <Panel className="flex flex-col gap-1.5 px-5 py-4 text-sm">
          <Removal s={s} />
        </Panel>
      </Section>
      {s.mounted_by && s.mounted_by.length > 0 && s.owner && (
        <Section title="Mounted by" count={s.mounted_by.length}>
          <div className="flex flex-wrap gap-2 px-1">
            {s.mounted_by.map((m) => (
              <RefPill key={m} to={`${pagePath(s.owner, "logs")}?svc=${encodeURIComponent(m)}`}>
                {m}
              </RefPill>
            ))}
          </div>
        </Section>
      )}
      {siblings.length > 0 && (
        <Section title={`Also ${s.owner}'s`} count={siblings.length}>
          <DataTable label={`Also ${s.owner}'s`} size="sm" minWidth={560}>
            <thead>
              <tr>
                <Th width="45%">Store</Th>
                <Th width="30%">Kind</Th>
                <Th width="25%" align="right">
                  Size
                </Th>
              </tr>
            </thead>
            <tbody>
              {siblings.map((o) => (
                <tr key={o.id} data-nav-row="">
                  <RowHead>
                    <Link to={`/data/${encodeURIComponent(o.id)}`} data-nav-link="" className="link font-mono text-[13px]">
                      {o.name}
                    </Link>
                  </RowHead>
                  <Td muted>{kindWord[o.kind]}</Td>
                  <Td mono muted align="right">
                    {sizeText(o.size)}
                  </Td>
                </tr>
              ))}
            </tbody>
          </DataTable>
        </Section>
      )}
    </>
  )
}

/** What happens to it, in one line or two. */
function Removal({ s }: { s: Store }) {
  if (!s.owner)
    return (
      <p className="m-0">
        Nothing will remove it: its preview is gone. <span className="text-muted-foreground">Delete it here, or keep it for a preview that comes back.</span>
      </p>
    )
  if (s.removal === "deleted") return <p className="m-0">{removalWord(s)}: Docker deletes the volume with its containers.</p>
  if (s.removal === "on_purge")
    return (
      <>
        <p className="m-0">The manifest's on_purge drops it:</p>
        <code className="font-mono text-[13px]">{s.purge}</code>
      </>
    )
  return (
    <p className="m-0">
      Kept: nothing in the manifest deletes it.{" "}
      <span className="text-muted-foreground">Add an on_purge hook for it, or delete it here after removing the preview.</span>
    </p>
  )
}
