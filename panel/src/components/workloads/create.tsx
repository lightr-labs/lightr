"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { Loading03Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useForm, useWatch } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { useCreateService } from "@/lib/api/workloads";
import { BUILD_ENGINES } from "@/lib/learning";

type Project = components["schemas"]["ProjectDTO"];

const schema = z.object({
  project_id: z.string().min(1, "Select project"),
  name: z.string().trim().min(2, "Min 2 chars"),
  environment: z.string().trim().min(1),
  engine: z.enum(BUILD_ENGINES),
  image: z.string().trim(),
  port: z.string().trim(),
  auto_port: z.boolean(),
  magic_domain: z.boolean(),
});

type Values = z.infer<typeof schema>;

export function CreateWorkloadDialog({
  open,
  onOpenChange,
  projects,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  projects: Project[];
}) {
  const create = useCreateService();
  const form = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: {
      project_id: projects[0]?.id ?? "",
      name: "",
      environment: "prod",
      engine: "auto",
      image: "",
      port: "3000",
      auto_port: true,
      magic_domain: false,
    },
  });

  const engineVal = useWatch({ control: form.control, name: "engine" });
  const autoPort = useWatch({ control: form.control, name: "auto_port" });

  const onSubmit = async (vals: Values) => {
    const portNum = vals.auto_port ? 0 : Number.parseInt(vals.port, 10) || 3000;
    try {
      await create.mutateAsync({
        project_id: vals.project_id,
        kind: "app",
        engine: vals.engine,
        name: vals.name,
        environment: vals.environment,
        image: vals.image || undefined,
        port: portNum,
        auto_port: vals.auto_port,
        magic_domain: vals.magic_domain,
      });
      toast.success("Created workload.");
      form.reset({ ...form.getValues(), name: "", image: "" });
      onOpenChange(false);
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="text-sm font-semibold">New workload</DialogTitle>
        </DialogHeader>
        <Form {...form}>
          <form onSubmit={form.handleSubmit(onSubmit)} className="flex flex-col gap-3.5">
            <FormField
              control={form.control}
              name="project_id"
              render={({ field }) => (
                <FormItem>
                  <FormLabel className="text-xs">Project</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger className="w-full">
                        <SelectValue placeholder="Select project" />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectGroup>
                        {projects.map((p) => (
                          <SelectItem key={p.id} value={p.id}>
                            {p.name}
                          </SelectItem>
                        ))}
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />

            <div className="grid grid-cols-2 gap-3">
              <FormField
                control={form.control}
                name="name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs">Name</FormLabel>
                    <FormControl>
                      <Input placeholder="web" {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name="environment"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs">Env</FormLabel>
                    <Select value={field.value} onValueChange={field.onChange}>
                      <FormControl>
                        <SelectTrigger className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectGroup>
                          <SelectItem value="prod">prod</SelectItem>
                          <SelectItem value="staging">staging</SelectItem>
                          <SelectItem value="dev">dev</SelectItem>
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>

            <div className="grid grid-cols-2 gap-3">
              <FormField
                control={form.control}
                name="engine"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs">Builder</FormLabel>
                    <Select value={field.value} onValueChange={field.onChange}>
                      <FormControl>
                        <SelectTrigger className="w-full font-mono text-xs">
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectGroup>
                          {BUILD_ENGINES.map((eng) => (
                            <SelectItem key={eng} value={eng} className="font-mono text-xs">
                              {eng}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name="port"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs">Port</FormLabel>
                    <FormControl>
                      <Input
                        placeholder="3000"
                        className="font-mono text-xs"
                        disabled={autoPort}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>

            {engineVal === "image" && (
              <FormField
                control={form.control}
                name="image"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs">Image</FormLabel>
                    <FormControl>
                      <Input placeholder="registry/org/app:tag" className="font-mono text-xs" {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            )}

            <div className="flex items-center justify-between gap-4 rounded-md border px-3 py-2 text-xs">
              <span>Auto port</span>
              <FormField
                control={form.control}
                name="auto_port"
                render={({ field }) => (
                  <Switch checked={field.value} onCheckedChange={field.onChange} />
                )}
              />
            </div>

            <div className="flex items-center justify-between gap-4 rounded-md border px-3 py-2 text-xs">
              <span>Auto domain</span>
              <FormField
                control={form.control}
                name="magic_domain"
                render={({ field }) => (
                  <Switch checked={field.value} onCheckedChange={field.onChange} />
                )}
              />
            </div>

            <DialogFooter className="pt-1">
              <Button type="button" variant="outline" size="sm" onClick={() => onOpenChange(false)}>
                Cancel
              </Button>
              <Button type="submit" size="sm" disabled={create.isPending}>
                {create.isPending && (
                  <HugeiconsIcon
                    icon={Loading03Icon}
                    data-icon="inline-start"
                    className="size-3.5 animate-spin"
                    strokeWidth={1.75}
                  />
                )}
                Create
              </Button>
            </DialogFooter>
          </form>
        </Form>
      </DialogContent>
    </Dialog>
  );
}
