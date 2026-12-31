// Round 3 mockups (T-14, T-15): the in-page switch between option A (the
// default) and option B, kept in the address as ?option=b.

import { useRouter } from "@/lib/router-context"
import { useOption } from "@/lib/use-option"

export function MockupSwitch({ a, b }: { a: string; b: string }) {
  const { setParams } = useRouter()
  const option = useOption()
  return (
    <div className="flex items-center gap-2">
      <span className="text-xs text-subtle">Mockup</span>
      <div role="radiogroup" aria-label="Mockup option" className="well flex">
        {(
          [
            ["a", `A · ${a}`],
            ["b", `B · ${b}`],
          ] as const
        ).map(([v, label]) => (
          <button
            key={v}
            type="button"
            role="radio"
            aria-checked={option === v}
            className="seg"
            onClick={() => setParams({ option: v === "a" ? null : v }, { replace: true })}
          >
            {label}
          </button>
        ))}
      </div>
    </div>
  )
}
