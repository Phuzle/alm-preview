import { clsx, type ClassValue } from "clsx"
import { twMerge } from "tailwind-merge"

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

/** A native <select> in the app's look. */
export const selectClass =
  "h-9 max-w-full min-w-0 rounded-lg border bg-background px-2.5 text-[13px] font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
