import { buttonVariants, EmptyState } from "@rehearsal/ui";
import { Link } from "react-router";

export function NotFoundPage() {
  return (
    <EmptyState
      title="There is nothing at this address"
      description="The link may be old, or the page may have moved."
      actions={
        <Link to="/" className={buttonVariants()}>
          Go to rehearsals
        </Link>
      }
    />
  );
}
