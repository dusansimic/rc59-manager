import { Link } from "react-router";
import { PagePlaceholder } from "@/components/PagePlaceholder";

export function NotFound() {
  return (
    <PagePlaceholder title="Page not found">
      <Link className="text-sm underline" to="/classrooms">
        Go to classrooms
      </Link>
    </PagePlaceholder>
  );
}
