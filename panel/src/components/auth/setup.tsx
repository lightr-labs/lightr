"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import {
  CheckmarkCircle02Icon,
  LockPasswordIcon,
  UserCircleIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";

import { AuthFrame } from "@/components/auth/frame";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { useSetup } from "@/lib/api/endpoints";
import { ApiError, errorMessage } from "@/lib/api/errors";

const setupSchema = z.object({
  name: z.string().trim().min(2, "Enter your full name."),
  username: z
    .string()
    .trim()
    .min(2, "At least 2 characters.")
    .regex(/^[a-zA-Z0-9._-]+$/, "Letters, numbers, dots, underscores, or hyphens only."),
  email: z.string().trim().email("Enter a valid email address."),
  password: z.string().min(12, "Use at least 12 characters."),
  org_name: z.string().trim().min(2, "Enter an organization name."),
  org_slug: z
    .string()
    .trim()
    .min(2, "Enter an organization slug.")
    .regex(/^[a-z0-9-]+$/, "Lowercase letters, numbers, and hyphens only."),
  project_name: z.string().trim().min(2, "Enter an initial project name."),
});

type SetupValues = z.infer<typeof setupSchema>;

function toSlug(raw: string): string {
  return raw
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}

interface SetupViewProps {
  panelVersion: string;
  initialized: boolean;
}

export function SetupView({ panelVersion, initialized }: SetupViewProps) {
  const router = useRouter();
  const setup = useSetup();
  const [locked, setLocked] = useState(initialized);
  const [serverError, setServerError] = useState<string | null>(null);

  const form = useForm<SetupValues>({
    resolver: zodResolver(setupSchema),
    defaultValues: {
      name: "",
      username: "",
      email: "",
      password: "",
      org_name: "",
      org_slug: "",
      project_name: "default",
    },
  });

  if (locked) {
    return (
      <AuthFrame
        panelVersion={panelVersion}
        title="Setup locked"
        description="This instance is already initialized."
      >
        <Card>
          <CardHeader className="flex flex-col gap-1.5">
            <CardTitle className="flex items-center gap-2 text-sm font-semibold text-foreground">
              <HugeiconsIcon
                icon={LockPasswordIcon}
                className="size-4 text-muted-foreground"
                strokeWidth={1.75}
              />
              Signup closed
            </CardTitle>
            <CardDescription>
              An owner account already exists on this engine.
            </CardDescription>
          </CardHeader>
          <CardFooter className="flex items-center justify-between gap-3 border-t">
            <Button variant="ghost" size="sm" asChild>
              <Link href="/connect">Engine status</Link>
            </Button>
            <Button size="sm" asChild>
              <Link href="/login">Sign in</Link>
            </Button>
          </CardFooter>
        </Card>
      </AuthFrame>
    );
  }

  const onSubmit = async (values: SetupValues) => {
    setServerError(null);
    try {
      const res = await setup.mutateAsync(values);
      toast.success("Workspace created.");
      const target = res.org?.slug ? `/${encodeURIComponent(res.org.slug)}` : "/";
      router.replace(target);
      router.refresh();
    } catch (err) {
      if (err instanceof ApiError && err.isSetupLocked) {
        setLocked(true);
        return;
      }
      setServerError(errorMessage(err, "Setup failed."));
    }
  };

  return (
    <AuthFrame
      panelVersion={panelVersion}
      title="Create workspace"
      description="Configure the owner account and initial project."
    >
      <Card>
        <CardHeader className="flex flex-col gap-1.5">
          <div className="flex w-full items-center justify-between gap-4">
            <CardTitle className="flex items-center gap-2 text-sm font-semibold text-foreground">
              <HugeiconsIcon
                icon={UserCircleIcon}
                className="size-4 text-muted-foreground"
                strokeWidth={1.75}
              />
              Owner account
            </CardTitle>
            <span className="font-mono text-[11px] text-muted-foreground">
              first-run
            </span>
          </div>
          <CardDescription>
            Creates the owner, organization, and first project atomically.
          </CardDescription>
        </CardHeader>

        <Separator />

        <Form {...form}>
          <form id="setup-form" onSubmit={form.handleSubmit(onSubmit)}>
            <CardContent className="flex flex-col gap-4 pt-4">
              {serverError && (
                <div className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
                  {serverError}
                </div>
              )}

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <FormField
                  control={form.control}
                  name="name"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel className="text-xs font-medium text-foreground">
                        Full name
                      </FormLabel>
                      <FormControl>
                        <Input
                          placeholder="Your name"
                          autoComplete="name"
                          className="h-8 text-xs"
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name="username"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel className="text-xs font-medium text-foreground">
                        Username
                      </FormLabel>
                      <FormControl>
                        <Input
                          placeholder="username"
                          autoComplete="username"
                          className="h-8 font-mono text-xs"
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              <FormField
                control={form.control}
                name="email"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs font-medium text-foreground">
                      Email
                    </FormLabel>
                    <FormControl>
                      <Input
                        type="email"
                        placeholder="you@domain.com"
                        autoComplete="email"
                        className="h-8 text-xs"
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name="password"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs font-medium text-foreground">
                      Password
                    </FormLabel>
                    <FormControl>
                      <Input
                        type="password"
                        placeholder="Minimum 12 characters"
                        autoComplete="new-password"
                        className="h-8 text-xs"
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <Separator className="my-0.5" />

              <div className="flex flex-col gap-3">
                <span className="text-xs font-semibold text-foreground">
                  Workspace
                </span>

                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <FormField
                    control={form.control}
                    name="org_name"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel className="text-xs font-medium text-foreground">
                          Organization
                        </FormLabel>
                        <FormControl>
                          <Input
                            placeholder="Organization name"
                            className="h-8 text-xs"
                            {...field}
                            onChange={(e) => {
                              field.onChange(e);
                              if (!form.getFieldState("org_slug").isDirty) {
                                form.setValue("org_slug", toSlug(e.target.value), {
                                  shouldValidate: true,
                                });
                              }
                            }}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name="org_slug"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel className="text-xs font-medium text-foreground">
                          Slug
                        </FormLabel>
                        <FormControl>
                          <Input
                            placeholder="org-slug"
                            className="h-8 font-mono text-xs"
                            {...field}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>

                <FormField
                  control={form.control}
                  name="project_name"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel className="text-xs font-medium text-foreground">
                        Initial project
                      </FormLabel>
                      <FormControl>
                        <Input
                          placeholder="default"
                          className="h-8 text-xs"
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>
            </CardContent>

            <CardFooter className="mt-5 flex items-center justify-between gap-3 border-t">
              <Button variant="ghost" size="sm" asChild>
                <Link href="/connect">Engine status</Link>
              </Button>
              <Button
                type="submit"
                size="sm"
                loading={setup.isPending}
              >
                <HugeiconsIcon
                  icon={CheckmarkCircle02Icon}
                  data-icon="inline-start"
                  strokeWidth={1.75}
                />
                Create workspace
              </Button>
            </CardFooter>
          </form>
        </Form>
      </Card>
    </AuthFrame>
  );
}
