import { Copy } from "lucide-react"
import { toast } from "sonner"
import { DataTable, RowHead, Td, Th } from "@/components/app/data-table"
import { DeleteData } from "@/components/app/delete-data"
import { CopyCommand, Facts, IconButton, PageHeader, Panel, Pill, Section, Tag, type Fact } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { Skeleton } from "@/components/ui/skeleton"
import { pagePath } from "@/lib/api"
import type { Snapshot } from "@/lib/api-types"
import { since } from "@/lib/preview-page"
import { useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { sharedServicePath } from "@/lib/shared"
import { deleteBlock, dropCommand, kindOf, statesOf, orphan, orphanWhy, sizeText, storePath, type Store, type StoreList } from "@/lib/stores"

/** One store: who it belongs to, where it lives, and what removing its
 * preview with data does to it. */
export default function StorePage({ id }: { id: string }) {
  const list = useApi<StoreList>("/api/data")
  const states = statesOf(useApi<Snapshot>("/api/previews").data?.previews ?? undefined)
  const { navigate } = useRouter()
  const all = list.data?.stores ?? []
  const s = all.find((x) => x.id === id)
  const crumbs = [{ label: "Data", to: "/data" }]
  if (list.isPending) return <Skeleton className="h-64 rounded-[14px]" />
  if (!s)
    return (
      <>
        <PageHeader title="No such store" crumbs={crumbs} />
        <p className="-mt-5 px-1 text-sm text-muted-foreground">{list.isError ? list.error.message : "It may have been deleted."}</p>
      </>
    )
  const siblings = all.filter((x) => x.id !== s.id && x.owner && x.owner === s.owner)
  const facts: Fact[] = [
    { label: "Kind", value: kindOf(s) },
    {
      label: "Belongs to",
      value: s.owner ? (
        <span className="flex items-center gap-2">
          <Link to={pagePath(s.owner)} className="link">
            {s.owner}
          </Link>
          {s.owner_down && <Tag>removed, data kept</Tag>}
        </span>
      ) : (
        <span className="text-muted-foreground">nobody ({orphanWhy(s)})</span>
      ),
    },
    {
      label: "Lives in",
      value:
        s.provider && s.service ? (
          <span>
            {s.service} on{" "}
            {s.provider_gone ? (
              <span className="text-muted-foreground">{s.provider} (gone)</span>
            ) : (
              <Link to={sharedServicePath(s.provider, s.service)} className="link">
                {s.provider}
              </Link>
            )}
          </span>
        ) : (
          "Docker"
        ),
    },
    ...(s.key ? [{ label: "Compose volume", value: s.key, mono: true }] : []),
    { label: "Size", value: sizeText(s.size), mono: true },
    ...(s.provider ? [{ label: "Known from", value: s.guessed ? "a guess from a consume_env URL" : "named in the manifest (data)" }] : []),
    ...(s.since ? [{ label: "First seen", value: since(s.since) === "just now" ? "just now" : `${since(s.since)} ago` }] : []),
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
            {s.kind === "volume" && (
              <DeleteData stores={[s]} look="button" blocked={deleteBlock(s, s.owner ? states?.[s.owner] : undefined)} onDeleted={() => navigate("/data")} />
            )}
          </>
        }
      />
      <Facts facts={facts} />
      <Section title={s.owner ? "If its preview is removed with data" : "Removal"}>
        <Panel className="flex flex-col gap-1.5 px-5 py-4 text-sm">
          <Removal s={s} />
        </Panel>
      </Section>
      {s.kind !== "volume" && <DropIt s={s} />}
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
                    <Link to={storePath(o.id)} data-nav-link="" className="link font-mono text-[13px]">
                      {o.name}
                    </Link>
                  </RowHead>
                  <Td muted>{kindOf(o)}</Td>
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

/** What happens to it, in a line or two. */
function Removal({ s }: { s: Store }) {
  switch (s.removal) {
    case "none":
      return (
        <p className="m-0">
          Nothing will remove it: the preview that made it is gone. <span className="text-muted-foreground">Delete it above once you're sure.</span>
        </p>
      )
    case "deleted":
      return <p className="m-0">Deleted with it: Docker deletes the volume with its containers.</p>
    case "on_purge":
      return (
        <>
          <p className="m-0">Its manifest's on_purge runs:</p>
          <code className="font-mono text-[13px]">{s.purge}</code>
          <p className="m-0 text-muted-foreground">Whether that drops this one is up to the script.</p>
        </>
      )
    default:
      return (
        <p className="m-0">
          Kept: nothing deletes it. <span className="text-muted-foreground">An on_purge hook in {s.owner}'s manifest can drop it.</span>
        </p>
      )
  }
}

/** An area can't be deleted from here: it lives inside another preview's
 * service. Say whose it is, where, and what to run there. */
function DropIt({ s }: { s: Store }) {
  const cmd = dropCommand(s)
  return (
    <Section title="Drop it yourself">
      <Panel className="flex flex-col gap-2 px-5 py-4 text-sm">
        <p className="m-0">
          It lives inside {s.service} on {s.provider}
          {s.provider_gone ? " (gone)" : ""}, so the dashboard doesn't delete it. {s.owner ? `It's ${s.owner}'s.` : "Nobody owns it."}{" "}
          {cmd ? `To drop it, run this in ${s.service} on ${s.provider}:` : `Drop it in ${s.service} on ${s.provider}.`}
        </p>
        {cmd && (
          <div>
            <CopyCommand command={cmd} />
          </div>
        )}
        {s.kind === "redis" && <p className="m-0 text-muted-foreground">This takes the name as a key prefix.</p>}
      </Panel>
    </Section>
  )
}
