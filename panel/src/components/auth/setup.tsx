"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { Loading03Icon, LockPasswordIcon } from "@hugeicons/core-free-icons";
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
  FormDescription,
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
        description="First-run onboarding is already complete on this engine."
        footer={
          <Link href="/connect" className="hover:text-foreground hover:underline">
            Engine status
          </Link>
        }
      >
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-sm font-medium">
              <HugeiconsIcon
                icon={LockPasswordIcon}
                className="size-4 text-muted-foreground"
                strokeWidth={1.75}
              />
              Public signup is permanently closed
            </CardTitle>
            <CardDescription>
              This instance already has an owner account. Sign in with an existing credential or invite link.
            </CardDescription>
          </CardHeader>
          <CardFooter>
            <Button asChild className="w-full active:scale-[0.98] motion-reduce:transform-none">
              <Link href="/login">Go to sign in</Link>
            </Button>
          </CardFooter>
        </Card>
      </AuthFrame>
    );
  }

  const onSubmit = async (values: SetupValues) => {
    setServerError(null);
    try {
      await setup.mutateAsync(values);
      toast.success("Workspace initialized.");
      router.replace("/overview");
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
      title="First-run setup"
      description="Create the owner account, organization, and initial project in one atomic step."
      footer={
        <>
          <span>Public signup closes permanently afterward.</span>
          <Link href="/connect" className="hover:text-foreground hover:underline">
            Engine status
          </Link>
        </>
      }
    >
      <Card>
        <Form {...form}>
          <form onSubmit={form.handleSubmit(onSubmit)}>
            <CardContent className="flex flex-col gap-4 pt-6">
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
                      <FormLabel className="text-xs">Full name</FormLabel>
                      <FormControl>
                        <Input placeholder="Ada Lovelace" autoComplete="name" {...field} />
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
                      <FormLabel className="text-xs">Username</FormLabel>
                      <FormControl>
                        <Input placeholder="ada" autoComplete="username" {...field} />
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
                    <FormLabel className="text-xs">Email</FormLabel>
                    <FormControl>
                      <Input
                        type="email"
                        placeholder="owner@example.com"
                        autoComplete="email"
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
                    <FormLabel className="text-xs">Password</FormLabel>
                    <FormControl>
                      <Input
                        type="password"
                        placeholder="Minimum 12 characters"
                        autoComplete="new-password"
                        {...field}
                      />
                    </FormControl>
                    <FormDescription className="text-xs">
                      Hashed on the engine with Argon2id.
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <Separator className="my-1" />

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <FormField
                  control={form.control}
                  name="org_name"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel className="text-xs">Organization</FormLabel>
                      <FormControl>
                        <Input
                          placeholder="Acme"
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
                      <FormLabel className="text-xs">Slug</FormLabel>
                      <FormControl>
                        <Input placeholder="acme" className="font-mono text-xs" {...field} />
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
                    <FormLabel className="text-xs">Initial project</FormLabel>
                    <FormControl>
                      <Input placeholder="default" {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </CardContent>

            <CardFooter className="pt-2">
              <Button
                type="submit"
                className="w-full active:scale-[0.98] motion-reduce:transform-none"
                disabled={setup.isPending}
              >
                {setup.isPending && (
                  <HugeiconsIcon
                    icon={Loading03Icon}
                    data-icon="inline-start"
                    className="size-4 animate-spin"
                    strokeWidth={1.75}
                  />
                )}
                Initialize workspace
              </Button>
            </CardFooter>
          </form>
        </Form>
      </Card>
    </AuthFrame>
  );
}
