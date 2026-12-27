"use client";

import { Loading03Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";

import { AuthFrame } from "@/components/auth/frame";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardFooter } from "@/components/ui/card";
import { useOAuthCallback } from "@/lib/api/endpoints";
import { errorMessage } from "@/lib/api/errors";

export function CallbackView({ panelVersion }: { panelVersion: string }) {
  const router = useRouter();
  const params = useSearchParams();
  const callback = useOAuthCallback();
  const ranRef = useRef(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (ranRef.current) return;
    ranRef.current = true;

    const code = params.get("code") || "";
    const state = params.get("state") || "";
    const queryKind = params.get("provider") || params.get("kind") || "";
    const storedKind =
      typeof window !== "undefined"
        ? sessionStorage.getItem("lightr_oauth_kind") || ""
        : "";
    const storedState =
      typeof window !== "undefined"
        ? sessionStorage.getItem("lightr_oauth_state") || ""
        : "";
    const kind = queryKind || storedKind;

    if (!code || !state || !kind) {
      queueMicrotask(() => setError("Missing OAuth callback parameters."));
      return;
    }
    if (!storedState || state !== storedState) {
      queueMicrotask(() => setError("OAuth state mismatch. Please retry sign-in."));
      return;
    }

    callback
      .mutateAsync({ kind, code, state })
      .then(() => {
        sessionStorage.removeItem("lightr_oauth_kind");
        sessionStorage.removeItem("lightr_oauth_state");
        toast.success("Signed in.");
        router.replace("/overview");
        router.refresh();
      })
      .catch((err) => {
        setError(errorMessage(err, "Sign-in callback verification failed."));
      });
  }, [callback, params, router]);

  return (
    <AuthFrame
      panelVersion={panelVersion}
      title={error ? "Sign-in failed" : "Verifying"}
      description={error ? "Callback rejected" : "Checking session"}
    >
      <Card>
        <CardContent className="flex items-center gap-3 py-6 text-sm text-muted-foreground">
          {!error ? (
            <>
              <HugeiconsIcon
                icon={Loading03Icon}
                className="size-4 animate-spin"
                strokeWidth={1.75}
              />
              <span>Confirming credentials...</span>
            </>
          ) : (
            <span className="text-destructive">{error}</span>
          )}
        </CardContent>
        {error && (
          <CardFooter>
            <Button asChild variant="outline" className="w-full">
              <Link href="/login">Back to sign in</Link>
            </Button>
          </CardFooter>
        )}
      </Card>
    </AuthFrame>
  );
}
