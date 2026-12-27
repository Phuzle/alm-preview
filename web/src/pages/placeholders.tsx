import { Link } from "@/components/app/router"

function Soon({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="flex max-w-2xl flex-col gap-3">
      <h1 className="text-xl font-semibold">{title}</h1>
      {children}
    </div>
  )
}

export function NotFoundPage() {
  return (
    <Soon title="No such page">
      <p className="text-sm text-muted-foreground">This address isn't a page of the dashboard.</p>
      <Link to="/" className="text-sm text-indigo-700 dark:text-indigo-300">
        All previews
      </Link>
    </Soon>
  )
}
