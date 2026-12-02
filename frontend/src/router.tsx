import { createBrowserRouter, type RouteObject } from "react-router";
import { AppShell } from "@/components/AppShell";
import { Home } from "@/routes/Home";
import { NotFound } from "@/routes/NotFound";

// Routes are loaded on demand to keep the first load small.
const lazy =
  <K extends string>(
    load: () => Promise<Record<K, React.ComponentType>>,
    name: K,
  ): RouteObject["lazy"] =>
  async () => ({ Component: (await load())[name] });

export const router = createBrowserRouter([
  {
    path: "/",
    element: <AppShell />,
    HydrateFallback: () => null,
    children: [
      { index: true, element: <Home /> },
      { path: "classrooms", lazy: lazy(() => import("@/routes/Classrooms"), "Classrooms") },
      {
        path: "classrooms/:id",
        lazy: lazy(() => import("@/routes/ClassroomView"), "ClassroomView"),
      },
      {
        path: "classrooms/:id/layout",
        lazy: lazy(() => import("@/routes/ClassroomLayout"), "ClassroomLayout"),
      },
      {
        path: "classrooms/:id/hosts",
        lazy: lazy(() => import("@/routes/ClassroomHosts"), "ClassroomHosts"),
      },
      { path: "jobs", lazy: lazy(() => import("@/routes/Jobs"), "Jobs") },
      { path: "jobs/:id", lazy: lazy(() => import("@/routes/JobDetail"), "JobDetail") },
      { path: "accounts", lazy: lazy(() => import("@/routes/Accounts"), "Accounts") },
      { path: "settings", lazy: lazy(() => import("@/routes/Settings"), "Settings") },
      { path: "*", element: <NotFound /> },
    ],
  },
]);
