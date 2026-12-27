"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import {
  FingerPrintIcon,
  Key01Icon,
  SecurityCheckIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";

import { AuthFrame } from "@/components/auth/frame";
import { OtpInput } from "@/components/auth/otp";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardFooter,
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
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  useLogin,
  useOAuthStart,
  usePasskeyLogin,
} from "@/lib/api/endpoints";
import { ApiError, errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";

const credentialsSchema = z.object({
  login: z.string().trim().min(1, "Enter your email or username."),
  password: z.string().min(1, "Enter your password."),
});

type CredentialsValues = z.infer<typeof credentialsSchema>;
type Capabilities = components["schemas"]["AuthCapabilities"];

interface LoginViewProps {
  panelVersion: string;
  capabilities: Capabilities | null;
}

export function LoginView({ panelVersion, capabilities }: LoginViewProps) {
  const router = useRouter();
  const loginMutation = useLogin();
  const passkeyMutation = usePasskeyLogin();
  const oauthStart = useOAuthStart();

  const [step, setStep] = useState<"credentials" | "totp">("credentials");
  const [cachedCreds, setCachedCreds] = useState<CredentialsValues | null>(null);
  const [totpCode, setTotpCode] = useState("");
  const [recoveryCode, setRecoveryCode] = useState("");
  const [mfaMode, setMfaMode] = useState<"otp" | "recovery">("otp");
  const [serverError, setServerError] = useState<string | null>(null);

  const form = useForm<CredentialsValues>({
    resolver: zodResolver(credentialsSchema),
    defaultValues: { login: "", password: "" },
  });

  const passwordAllowed = capabilities?.password_login !== false;
  const passkeysAvailable = Boolean(capabilities?.passkeys);
  const providers = capabilities?.providers ?? [];

  const handleAuthError = (err: unknown, fallback: string) => {
    if (err instanceof ApiError && err.isRateLimited) {
      const wait = err.retryAfter ? ` Try again in ${err.retryAfter}s.` : "";
      setServerError(`Too many attempts.${wait}`);
      return;
    }
    setServerError(errorMessage(err, fallback));
  };

  const onCredentialsSubmit = async (values: CredentialsValues) => {
    setServerError(null);
    try {
      await loginMutation.mutateAsync(values);
      toast.success("Signed in.");
      router.replace("/overview");
      router.refresh();
    } catch (err) {
      if (err instanceof ApiError && err.requiresTotp) {
        setCachedCreds(values);
        setStep("totp");
        setServerError(null);
        return;
      }
      handleAuthError(err, "Invalid email, username, or password.");
    }
  };

  const onVerifyMfa = async () => {
    if (!cachedCreds) {
      setStep("credentials");
      return;
    }
    setServerError(null);
    try {
      await loginMutation.mutateAsync({
        ...cachedCreds,
        ...(mfaMode === "otp"
          ? { totp_code: totpCode.trim() }
          : { recovery_code: recoveryCode.trim() }),
      });
      toast.success("Signed in.");
      router.replace("/overview");
      router.refresh();
    } catch (err) {
      handleAuthError(err, "Verification code rejected.");
    }
  };

  const onPasskey = async () => {
    setServerError(null);
    try {
      await passkeyMutation.mutateAsync();
      toast.success("Signed in with passkey.");
      router.replace("/overview");
      router.refresh();
    } catch (err) {
      handleAuthError(err, "Passkey authentication failed.");
    }
  };

  const onOAuth = async (kind: string) => {
    setServerError(null);
    try {
      const res = await oauthStart.mutateAsync({ kind });
      sessionStorage.setItem("lightr_oauth_kind", kind);
      sessionStorage.setItem("lightr_oauth_state", res.state);
      window.location.assign(res.auth_url);
    } catch (err) {
      handleAuthError(err, `Failed to start ${kind} sign-in.`);
    }
  };

  if (step === "totp") {
    return (
      <AuthFrame
        panelVersion={panelVersion}
        title="Two-factor"
        description="6-digit OTP or recovery code"
      >
        <Card className="gap-0 py-0">
          <CardContent className="flex flex-col gap-4 py-5">
            {serverError && (
              <div className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
                {serverError}
              </div>
            )}

            <Tabs
              value={mfaMode}
              onValueChange={(v) => {
                setMfaMode(v === "recovery" ? "recovery" : "otp");
                setServerError(null);
              }}
            >
              <TabsList className="grid w-full grid-cols-2">
                <TabsTrigger value="otp">Authenticator</TabsTrigger>
                <TabsTrigger value="recovery">Recovery code</TabsTrigger>
              </TabsList>

              <TabsContent value="otp" className="pt-4">
                <OtpInput
                  value={totpCode}
                  onChange={setTotpCode}
                  disabled={loginMutation.isPending}
                  invalid={Boolean(serverError)}
                />
              </TabsContent>

              <TabsContent value="recovery" className="pt-4">
                <div className="flex flex-col gap-2">
                  <Label htmlFor="recovery-code" className="text-xs font-medium">
                    One-time recovery code
                  </Label>
                  <Input
                    id="recovery-code"
                    placeholder="Enter recovery code"
                    className="font-mono text-sm"
                    value={recoveryCode}
                    onChange={(e) => setRecoveryCode(e.target.value)}
                    disabled={loginMutation.isPending}
                  />
                </div>
              </TabsContent>
            </Tabs>
          </CardContent>

          <CardFooter className="justify-between gap-2 border-t py-3.5">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => {
                setStep("credentials");
                setTotpCode("");
                setRecoveryCode("");
                setServerError(null);
              }}
            >
              Back
            </Button>
            <Button
              type="button"
              size="sm"
              onClick={onVerifyMfa}
              loading={loginMutation.isPending}
              disabled={
                mfaMode === "otp"
                  ? totpCode.replace(/\s/g, "").length < 6
                  : recoveryCode.trim().length < 4
              }
            >
              <HugeiconsIcon
                icon={SecurityCheckIcon}
                data-icon="inline-start"
                strokeWidth={1.75}
              />
              Verify
            </Button>
          </CardFooter>
        </Card>
      </AuthFrame>
    );
  }

  return (
    <AuthFrame
      panelVersion={panelVersion}
      title="Sign in"
      description="Control plane access"
    >
      <Card className="gap-0 py-0">
        <CardContent className="flex flex-col gap-4 py-5">
          {serverError && (
            <div className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
              {serverError}
            </div>
          )}

          {passwordAllowed && (
            <Form {...form}>
              <form
                onSubmit={form.handleSubmit(onCredentialsSubmit)}
                className="flex flex-col gap-3.5"
              >
                <FormField
                  control={form.control}
                  name="login"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel className="text-xs">Email or username</FormLabel>
                      <FormControl>
                        <Input
                          placeholder="owner@example.com"
                          autoComplete="username"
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
                          placeholder="Enter password"
                          autoComplete="current-password"
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <Button
                  type="submit"
                  className="mt-1 w-full"
                  loading={loginMutation.isPending}
                >
                  Sign in
                </Button>
              </form>
            </Form>
          )}

          {(passkeysAvailable || providers.length > 0) && (
            <>
              {passwordAllowed && (
                <div className="flex items-center gap-3 text-[11px] text-muted-foreground">
                  <Separator className="flex-1" />
                  <span>or</span>
                  <Separator className="flex-1" />
                </div>
              )}

              <div className="flex flex-col gap-2">
                {passkeysAvailable && (
                  <Button
                    type="button"
                    variant="outline"
                    className="w-full"
                    onClick={onPasskey}
                    loading={passkeyMutation.isPending}
                  >
                    <HugeiconsIcon
                      icon={FingerPrintIcon}
                      data-icon="inline-start"
                      strokeWidth={1.75}
                    />
                    Continue with passkey
                  </Button>
                )}

                {providers.map((prov) => (
                  <Button
                    key={prov.key}
                    type="button"
                    variant="outline"
                    className="w-full"
                    onClick={() => onOAuth(prov.key)}
                    loading={oauthStart.isPending}
                  >
                    <HugeiconsIcon
                      icon={Key01Icon}
                      data-icon="inline-start"
                      strokeWidth={1.75}
                    />
                    Continue with {prov.label}
                  </Button>
                ))}
              </div>
            </>
          )}

          {!passwordAllowed && !passkeysAvailable && providers.length === 0 && (
            <p className="text-center text-xs text-muted-foreground">
              No sign-in methods enabled. Use CLI recovery login.
            </p>
          )}
        </CardContent>
        <CardFooter className="justify-between border-t py-3">
          <Link
            href="/connect"
            className="font-mono text-[11px] text-muted-foreground transition-colors hover:text-foreground"
          >
            Engine status
          </Link>
        </CardFooter>
      </Card>
    </AuthFrame>
  );
}
