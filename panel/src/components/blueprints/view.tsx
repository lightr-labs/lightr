"use client";

import { Rocket01Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { RuntimeMark } from "@/components/shared/marks";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { errorMessage } from "@/lib/api/errors";
import {
  useDeployBlueprint,
  usePreviewBlueprint,
  type BlueprintPlan,
} from "@/lib/api/platform";

const SAMPLE_YAML = `name: app-stack
project: default
environment: prod
compose: |
  services:
    web:
      image: nginx:alpine
      ports:
        - "80"
`;

export function BlueprintsView() {
  const router = useRouter();
  const { activeOrg, href } = useOrgContext();
  const preview = usePreviewBlueprint();
  const deploy = useDeployBlueprint();

  const [yaml, setYaml] = useState(SAMPLE_YAML);
  const [domain, setDomain] = useState("");
  const [plan, setPlan] = useState<BlueprintPlan | null>(null);

  const onPreview = async () => {
    try {
      const res = await preview.mutateAsync({ yaml, domain: domain.trim() || undefined });
      setPlan(res);
      toast.success("Template validated.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onDeploy = async () => {
    try {
      const res = await deploy.mutateAsync({
        yaml,
        orgId: activeOrg?.id,
        domain: domain.trim() || undefined,
      });
      toast.success(`Deployed ${res.service.name}.`);
      router.push(href(`/workloads/${res.service.id}`));
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex items-center gap-2.5">
        <RuntimeMark runtime="template" size="md" />
        <div className="flex flex-col gap-0.5">
          <h1 className="text-xl font-semibold tracking-tight text-foreground">Templates</h1>
          <p className="text-xs text-muted-foreground">
            Deploy multi-service stacks from a YAML manifest.
          </p>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card className="gap-0 py-0">
          <CardHeader className="border-b py-3.5">
            <CardTitle className="text-sm">Stack definition</CardTitle>
            <CardDescription className="text-xs">Preview services, ports, and domains before launching.</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3 py-4">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="tpl-domain" className="text-xs">Custom domain (optional)</Label>
              <Input
                id="tpl-domain"
                placeholder="stack.example.com"
                value={domain}
                onChange={(e) => setDomain(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="tpl-yaml" className="text-xs">YAML manifest</Label>
              <Textarea
                id="tpl-yaml"
                value={yaml}
                onChange={(e) => setYaml(e.target.value)}
                className="min-h-64 font-mono text-xs"
              />
            </div>
          </CardContent>
          <CardFooter className="justify-between border-t py-3">
            <Button
              variant="outline"
              size="sm"
              loading={preview.isPending}
              onClick={() => void onPreview()}
            >
              Preview
            </Button>
            <Button
              size="sm"
              loading={deploy.isPending}
              onClick={() => void onDeploy()}
            >
              <HugeiconsIcon icon={Rocket01Icon} data-icon="inline-start" strokeWidth={1.75} />
              Deploy template
            </Button>
          </CardFooter>
        </Card>

        <Card className="gap-0 py-0">
          <CardHeader className="border-b py-3.5">
            <CardTitle className="text-sm">Resolved plan</CardTitle>
          </CardHeader>
          <CardContent className="py-4 text-xs">
            {!plan ? (
              <div className="py-12 text-center text-muted-foreground">
                Run Preview to inspect services and domains.
              </div>
            ) : (
              <div className="flex flex-col gap-2.5">
                <div className="flex justify-between">
                  <span className="text-muted-foreground">Stack name</span>
                  <span className="font-mono font-medium">{plan.name}</span>
                </div>
                <div className="flex justify-between">
                  <span className="text-muted-foreground">Project</span>
                  <span className="font-mono">{plan.project}</span>
                </div>
                <div className="flex justify-between">
                  <span className="text-muted-foreground">Environment</span>
                  <span className="font-mono">{plan.environment}</span>
                </div>
                {plan.domains && plan.domains.length > 0 && (
                  <div className="border-t pt-2.5">
                    <div className="mb-1.5 text-muted-foreground">Domains</div>
                    <div className="flex flex-col gap-1">
                      {plan.domains.map((d) => (
                        <div key={d.hostname} className="font-mono text-[11px] text-foreground">
                          {d.hostname}
                        </div>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </FadeIn>
  );
}
