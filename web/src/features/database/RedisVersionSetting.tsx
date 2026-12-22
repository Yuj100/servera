import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { ErrorState } from "@/components/ui/EmptyState";
import { SkeletonRows } from "@/components/ui/Skeleton";
import { api, errorMessage } from "@/lib/api";
import { keys, useIsAdmin } from "@/lib/queries";
import { Setting } from "../service/settings/primitives";
import { SupportRow } from "./SupportRow";
import type { ServiceContext } from "../service/ServicePage";

const MODULES: Record<string, string> = {
  json: "JSON",
  search: "Search",
  bf: "Bloom filters",
  ldap: "LDAP",
};

/**
 * What a Redis database runs (ADR 0027): Valkey's version, its image and the modules it loads, and
 * the move to Valkey's bundle (JSON, Search, Bloom filters), checked against the data at deploy.
 */
export function RedisVersionSetting({ ctx }: { ctx: ServiceContext }) {
  const { service, deployment } = ctx.node;
  const envId = ctx.environment.id;
  const qc = useQueryClient();
  const isOwner = useIsAdmin();
  const running = deployment?.status === "active";
  const key = keys.dbVersion(service.id, envId);
  const info = useQuery({
    queryKey: key,
    queryFn: () => api.redisVersion(service.id, envId),
    enabled: running,
  });
  const update = useMutation({
    mutationFn: () => api.dbUpdateImage(service.id, envId),
    onSuccess: () => {
      ctx.markPending();
      toast.info("Deploy the database to run Valkey's bundle");
      void qc.invalidateQueries({ queryKey: key });
    },
  });
  const d = info.data;
  const bundled = !!d && d.modules.some((m) => m !== "ldap");

  return (
    <Setting
      title="Version"
      description="The server this database runs and the modules it loads."
      keywords="version valkey redis image modules json search bloom bundle upgrade"
    >
      {!running ? (
        <p className="text-body text-fg-muted">
          Start the database to see its version.
        </p>
      ) : info.isError ? (
        <ErrorState
          message={errorMessage(info.error)}
          onRetry={() => void info.refetch()}
        />
      ) : !d ? (
        <SkeletonRows rows={2} />
      ) : (
        <div className="flex flex-col gap-3">
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 text-body">
            <dt className="text-fg-muted">Version</dt>
            <dd className="font-medium">
              {d.server === "valkey" ? "Valkey" : "Redis"} {d.version}
            </dd>
            <SupportRow name={d.server === "valkey" ? "Valkey" : "Redis"} support={d.support} />
            <dt className="text-fg-muted">Modules</dt>
            <dd className="flex flex-wrap gap-1.5">
              {d.modules.length === 0 ? (
                <span className="text-fg-muted">None</span>
              ) : (
                d.modules.map((m) => (
                  <Badge key={m} tone="neutral">
                    {MODULES[m] ?? m}
                  </Badge>
                ))
              )}
            </dd>
          </dl>

          {d.updateImage && (
            <div className="flex items-center gap-3 rounded-card bg-surface-2/60 px-4 py-3">
              <p className="min-w-0 flex-1 text-caption leading-snug">
                <span className="font-medium">
                  {bundled
                    ? "A newer Valkey bundle is available."
                    : "Valkey's bundle adds JSON documents, search and Bloom filters."}
                </span>{" "}
                <span className="text-fg-muted">
                  Same data, applied with a deploy. If the image cannot load the
                  data, the database keeps running as it is.
                </span>
              </p>
              {isOwner && (
                <Button
                  size="sm"
                  variant="outline"
                  loading={update.isPending}
                  onClick={() => update.mutate()}
                >
                  Update
                </Button>
              )}
            </div>
          )}
        </div>
      )}
    </Setting>
  );
}
