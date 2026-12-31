// A preview's service switched to another preview's shared one, and back
// (T-23): `alm pv up --share` / `--unshare`, from the Services tab. Pure,
// tested with `bun test`.

import type { SharedService } from "./api-types"

/** The shared services preview id could use for its service: other
 * previews' shareable services that are up on the shared network, the
 * same name first, without the one it uses now. */
export function shareChoices(shared: SharedService[] | null | undefined, id: string, service: string, current?: string): SharedService[] {
  return (shared ?? [])
    .filter((s) => s.provider !== id && s.alias !== "" && !s.provider_state.startsWith("down") && `${s.provider}.${s.service}` !== current)
    .sort((a, b) => Number(b.service === service) - Number(a.service === service) || a.provider.localeCompare(b.provider) || a.service.localeCompare(b.service))
}

/** The command the dashboard runs, for the confirm. */
export function shareCommand(service: string, provider: string, providerService: string): string {
  return `alm pv up --share ${service}=${provider}${providerService !== service ? `.${providerService}` : ""}`
}

export interface ConfirmText {
  title: string
  body: string
  command: string
  button: string
}

/** The confirm for using choice in place of id's own service: what comes
 * up again and what restarts. */
export function shareText(id: string, service: string, choice: Pick<SharedService, "provider" | "service">, current?: string): ConfirmText {
  const from = `${choice.provider}'s ${choice.service}`
  const instead = current
    ? `It stops using ${current}'s, whose on_detach runs if it has one.`
    : `Its own ${service} container is replaced, and its data stays in its volumes.`
  return {
    title: `Use ${from} in ${id}?`,
    body: `${id} comes up again with ${from} in place of its ${service}. Compose recreates the services whose settings change, so they restart. ${instead} ${choice.provider}'s on_attach runs, if it has one.`,
    command: shareCommand(service, choice.provider, choice.service),
    button: `Use ${from}`,
  }
}

/** The confirm for running id's own service again. */
export function unshareText(id: string, service: string, provider: string): ConfirmText {
  return {
    title: `Run ${id}'s own ${service}?`,
    body: `${id} comes up again running its own ${service} from its compose files, in place of ${provider}'s. Compose recreates the services whose settings change, so they restart. ${provider}'s on_detach runs, if it has one.`,
    command: `alm pv up --unshare ${service}`,
    button: `Run its own ${service}`,
  }
}
