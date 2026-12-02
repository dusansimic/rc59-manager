import { BriefcaseBusiness, DoorOpen, Settings, Users } from "lucide-react";
import { Suspense } from "react";
import { NavLink, Outlet } from "react-router";
import { SessionBar } from "@/components/SessionBar";
import { UnlockDialog } from "@/components/UnlockDialog";
import { cn } from "@/lib/utils";

const nav = [
  { to: "/classrooms", label: "Classrooms", icon: DoorOpen },
  { to: "/jobs", label: "Jobs", icon: BriefcaseBusiness },
  { to: "/accounts", label: "Accounts", icon: Users },
  { to: "/settings", label: "Settings", icon: Settings },
];

export function AppShell() {
  return (
    <div className="flex h-screen bg-background text-foreground">
      <aside className="flex w-48 shrink-0 flex-col border-r bg-sidebar text-sidebar-foreground">
        <div className="px-4 py-3 text-base font-semibold">rc59-manager</div>
        <nav className="flex flex-col gap-0.5 px-2">
          {nav.map(({ to, label, icon: Icon }) => (
            <NavLink
              key={to}
              to={to}
              className={({ isActive }) =>
                cn(
                  "flex items-center gap-2 rounded-md px-3 py-1.5 text-sm hover:bg-sidebar-accent",
                  isActive && "bg-sidebar-accent font-medium",
                )
              }
            >
              <Icon className="size-4" />
              {label}
            </NavLink>
          ))}
        </nav>
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-11 items-center justify-end gap-2 border-b px-4 text-sm">
          <SessionBar />
        </header>
        <main className="min-h-0 flex-1 overflow-auto p-5">
          <Suspense fallback={<p className="text-sm text-muted-foreground">Loading...</p>}>
            <Outlet />
          </Suspense>
        </main>
      </div>
      <UnlockDialog />
    </div>
  );
}
