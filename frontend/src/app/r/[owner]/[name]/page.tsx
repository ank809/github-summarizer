import { Suspense } from "react";
import { Workspace, WorkspaceSkeleton } from "@/components/Workspace";

// The workspace reads the owner and name from the URL on the client; Suspense
// lets the static shell render while those params resolve at request time.
export default function RepoPage() {
  return (
    <Suspense fallback={<WorkspaceSkeleton />}>
      <Workspace />
    </Suspense>
  );
}
