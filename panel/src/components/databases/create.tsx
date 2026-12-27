"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { Loading03Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useForm } from "react-hook-form";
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
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { useCreateService } from "@/lib/api/workloads";

type Project = components["schemas"]["ProjectDTO"];

const DB_PRESETS = [
  { id: "postgres", defaultVersion: "17-alpine", port: 5432 },
  { id: "pgvector", defaultVersion: "pg17", port: 5432 },
  { id: "mysql", defaultVersion: "8.4", port: 3306 },
  { id: "mariadb", defaultVersion: "11", port: 3306 },
  { id: "redis", defaultVersion: "7-alpine", port: 6379 },
  { id: "valkey", defaultVersion: "8-alpine", port: 6379 },
  { id: "mongo", defaultVersion: "7", port: 27017 },
  { id: "clickhouse", defaultVersion: "24-alpine", port: 8123 },
] as const;

const schema = z.object({
  project_id: z.string().min(1, "Select project"),
  name: z.string().trim().min(2, "Min 2 chars"),
  engine: z.string().min(1),
  version: z.string().trim().min(1),
  environment: z.string().trim().min(1),
  username: z.string().trim(),
  dbname: z.string().trim(),
  password: z.string(),
});

type Values = z.infer<typeof schema>;

export function CreateDatabaseDialog({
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
      engine: DB_PRESETS[0].id,
      version: DB_PRESETS[0].defaultVersion,
      environment: "prod",
      username: "",
      dbname: "",
      password: "",
    },
  });

  const onSubmit = async (vals: Values) => {
    const preset = DB_PRESETS.find((p) => p.id === vals.engine) ?? DB_PRESETS[0];
    const spec = JSON.stringify({
      version: vals.version,
      username: vals.username || undefined,
      dbname: vals.dbname || undefined,
      password_plain: vals.password || undefined,
      encrypted: true,
    });
    try {
      await create.mutateAsync({
        project_id: vals.project_id,
        kind: "database",
        engine: vals.engine,
        name: vals.name,
        environment: vals.environment,
        port: preset.port,
        auto_port: false,
        image: `${vals.engine}:${vals.version}`,
        spec_json: spec,
      });
      toast.success("Database provisioned.");
      form.reset({ ...form.getValues(), name: "", password: "" });
      onOpenChange(false);
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="text-sm font-semibold">New database</DialogTitle>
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
                      <Input placeholder="db" {...field} />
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
                    <FormLabel className="text-xs">Engine</FormLabel>
                    <Select
                      value={field.value}
                      onValueChange={(next) => {
                        field.onChange(next);
                        const match = DB_PRESETS.find((p) => p.id === next);
                        if (match) form.setValue("version", match.defaultVersion);
                      }}
                    >
                      <FormControl>
                        <SelectTrigger className="w-full font-mono text-xs">
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectGroup>
                          {DB_PRESETS.map((preset) => (
                            <SelectItem key={preset.id} value={preset.id} className="font-mono text-xs">
                              {preset.id}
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
                name="version"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs">Version</FormLabel>
                    <FormControl>
                      <Input className="font-mono text-xs" {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>

            <div className="grid grid-cols-2 gap-3">
              <FormField
                control={form.control}
                name="username"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs">User</FormLabel>
                    <FormControl>
                      <Input placeholder="auto" className="font-mono text-xs" {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name="dbname"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs">Database</FormLabel>
                    <FormControl>
                      <Input placeholder="app" className="font-mono text-xs" {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>

            <FormField
              control={form.control}
              name="password"
              render={({ field }) => (
                <FormItem>
                  <FormLabel className="text-xs">Password</FormLabel>
                  <FormControl>
                    <Input type="password" placeholder="auto-generated if empty" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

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
                Provision
              </Button>
            </DialogFooter>
          </form>
        </Form>
      </DialogContent>
    </Dialog>
  );
}
