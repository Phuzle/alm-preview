// /__parts, in the dev server only: the shared parts with sample data, the
// way the mockups use them. Pages copy from here.

import { ExternalLink, MoreHorizontal, Pause, Play, RotateCw, ScrollText, Square, Trash2 } from "lucide-react"
import { DataTable, RowHead, RowLink, RowTrouble, Td, Th, Tr } from "@/components/app/data-table"
import { Facts, IconButton, Middle, PageHeader, Pill, RefPill, Section, StatePill, Tag } from "@/components/app/parts"

const rows = [
  { id: "shop/checkout", state: "failed, running", trouble: "api exited 1 · 3 min ago", services: "4 / 5", uses: "sso/main", memory: "410 MiB" },
  { id: "shop/storefront", state: "running", services: "11 / 11", uses: "sso/main", memory: "1.5 GiB" },
  { id: "sso/main", state: "running", services: "6 / 6", provides: 6, memory: "6.8 GiB" },
  { id: "hello/main", state: "running", current: true, services: "2 / 2", memory: "22 MiB" },
  { id: "hello/feat-login", state: "sleeping", services: "0 / 2", memory: "" },
  { id: "hello/search", state: "partial (1/2 running)", services: "1 / 2", memory: "96 MiB" },
]

export default function PartsPage() {
  return (
    <>
      <PageHeader
        crumbs={[
          { label: "Previews", to: "/" },
          { label: "shop", to: "/?q=shop" },
        ]}
        title="storefront"
        pill={<StatePill state="running" />}
        actions={
          <>
            <a className="btn btn-primary" href="#open">
              <ExternalLink className="size-[15px]" aria-hidden="true" />
              Open
            </a>
            <IconButton label="Restart">
              <RotateCw />
            </IconButton>
            <IconButton label="Sleep">
              <Pause />
            </IconButton>
            <IconButton label="Stop" disabledWhy="sso/main is used by shop/storefront: stop that first">
              <Square />
            </IconButton>
            <IconButton label="Remove">
              <Trash2 />
            </IconButton>
          </>
        }
      />
      <Facts
        facts={[
          { label: "Address", value: <a className="link">storefront.shop.localhost</a>, mono: true },
          { label: "Commit", value: <a className="link">cc50f60</a>, mono: true },
          { label: "Uses", value: <a className="link">sso/main</a> },
          { label: "Memory", value: "1.5 GiB", mono: true },
          { label: "Up since", value: "2 h" },
        ]}
      />
      <Section title="Pills">
        <div className="flex flex-wrap gap-2 px-1">
          <StatePill state="running" />
          <StatePill state="running, healthy" />
          <StatePill state="sleeping" />
          <StatePill state="sleeping" suffix="wakes" />
          <StatePill state="partial (1/2 running)" />
          <StatePill state="starting" />
          <StatePill state="failed" />
          <StatePill state="missing" />
          <Pill tone="ok">Attached · 17:41</Pill>
          <RefPill to="/shared">sso/main</RefPill>
          <Tag>current</Tag>
        </div>
      </Section>
      <Section title="shop" count={rows.length}>
        <DataTable label="Previews">
          <thead>
            <tr>
              <Th width="34%">Preview</Th>
              <Th width="15%">State</Th>
              <Th width="12%">Services</Th>
              <Th width="17%">Uses</Th>
              <Th width="10%" align="right">
                Memory
              </Th>
              <Th width="12%" align="right" />
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <Tr key={r.id} to={`/p/${r.id}`} open={`https://${r.id.split("/").reverse().join(".")}.localhost`}>
                <RowHead>
                  <RowLink to={`/p/${r.id}`}>{r.id}</RowLink>
                  {r.current && (
                    <span className="ml-2">
                      <Tag>current</Tag>
                    </span>
                  )}
                  {r.trouble && <RowTrouble>{r.trouble}</RowTrouble>}
                </RowHead>
                <Td>
                  <StatePill state={r.state} />
                </Td>
                <Td muted>{r.services}</Td>
                <Td>
                  {r.uses ? (
                    <RefPill to="/shared">{r.uses}</RefPill>
                  ) : (
                    <span className="text-muted-foreground">{r.provides ? `provides ${r.provides}` : "—"}</span>
                  )}
                </Td>
                <Td align="right" mono>
                  {r.memory || <span className="text-muted-foreground">0</span>}
                </Td>
                <Td align="right">
                  <IconButton label={r.state === "sleeping" ? "Wake and open" : "Open its address"}>
                    {r.state === "sleeping" ? <Play /> : <ExternalLink />}
                  </IconButton>
                  <IconButton label="Logs">
                    <ScrollText />
                  </IconButton>
                  <IconButton label="More">
                    <MoreHorizontal />
                  </IconButton>
                </Td>
              </Tr>
            ))}
          </tbody>
        </DataTable>
      </Section>
      <Section title="Fixed addresses">
        <DataTable size="sm" minWidth={520} label="Fixed addresses">
          <thead>
            <tr>
              <Th>Fixed address</Th>
              <Th>Held by</Th>
              <Th>Service</Th>
            </tr>
          </thead>
          <tbody>
            <Tr>
              <RowHead>
                <Middle className="font-mono text-[12.5px]" text="notifications.storefront.shop.localhost" max={30} />
              </RowHead>
              <Td>
                <a className="link">sso/main</a>
              </Td>
              <Td muted>keycloak</Td>
            </Tr>
          </tbody>
        </DataTable>
      </Section>
    </>
  )
}
