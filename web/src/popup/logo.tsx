// Icon A, stacked previews (assets/icon.svg), cropped to its art. The mask
// ids are prefixed so they can't meet another copy's.
export function LogoA({ className }: { className?: string }) {
  return (
    <svg viewBox="16 16 96 96" aria-hidden="true" className={className}>
      <mask id="pv-pop-front" maskUnits="userSpaceOnUse" x="0" y="0" width="128" height="128">
        <rect width="128" height="128" fill="#fff" />
        <rect x="12" y="60" width="72" height="56" rx="14" fill="#000" />
      </mask>
      <mask id="pv-pop-middle" maskUnits="userSpaceOnUse" x="0" y="0" width="128" height="128">
        <rect width="128" height="128" fill="#fff" />
        <rect x="28" y="36" width="72" height="56" rx="14" fill="#000" />
      </mask>
      <g mask="url(#pv-pop-front)">
        <rect x="48" y="16" width="64" height="48" rx="10" fill="#B4BEFE" mask="url(#pv-pop-middle)" />
        <rect x="32" y="40" width="64" height="48" rx="10" fill="#818CF8" />
      </g>
      <rect x="16" y="64" width="64" height="48" rx="10" fill="#4F46E5" />
      <path d="M16 80V74a10 10 0 0 1 10-10h44a10 10 0 0 1 10 10v6z" fill="#3730A3" />
      <circle cx="26" cy="72" r="3" fill="#fff" />
      <circle cx="36" cy="72" r="3" fill="#fff" />
    </svg>
  )
}
