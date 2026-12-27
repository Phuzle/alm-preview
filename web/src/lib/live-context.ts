import { createContext, useContext } from "react"

/** The app's event stream: connecting, live, or lost (retrying). */
export type Live = "connecting" | "live" | "lost" | "paused"

export const LiveContext = createContext<Live>("connecting")
export const useLive = () => useContext(LiveContext)
