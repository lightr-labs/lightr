"use client";

import {
  Add01Icon,
  Copy01Icon,
  Delete02Icon,
  Mail01Icon,
  UserGroupIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { MediaAvatar } from "@/components/shared/avatar";
import { ConfirmDialog } from "@/components/shared/confirm";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { errorMessage } from "@/lib/api/errors";
import {
  useCreateOrgInvite,
  useEmailConfig,
  useMembers,
  useOrgInvites,
  useRemoveMember,
  useResendOrgInvite,
  useRevokeOrgInvite,
  useUpdateMemberRole,
} from "@/lib/api/platform";

const ROLES = ["owner", "admin", "developer", "viewer"] as const;

export function TeamView() {
  const { activeOrg } = useOrgContext();
  const orgId = activeOrg?.id;

  const { data: members = [], isLoading: membersLoading } = useMembers(orgId);
  const { data: invites = [], isLoading: invitesLoading } = useOrgInvites(orgId);
  const { data: emailCfg } = useEmailConfig(orgId);
  const updateRole = useUpdateMemberRole(orgId);
  const removeMember = useRemoveMember(orgId);
  const createInvite = useCreateOrgInvite(orgId);
  const resendInvite = useResendOrgInvite(orgId);
  const revokeInvite = useRevokeOrgInvite(orgId);

  const [inviteEmail, setInviteEmail] = useState("");
  const [inviteRole, setInviteRole] = useState<string>("developer");
  const [issuedLink, setIssuedLink] = useState<string | null>(null);
  const [memberToRemove, setMemberToRemove] = useState<{ id: string; label: string } | null>(null);
  const [inviteToRevoke, setInviteToRevoke] = useState<string | null>(null);
  const emailActive = Boolean(emailCfg?.enabled && emailCfg?.configured);

  const onInvite = async () => {
    try {
      const res = await createInvite.mutateAsync({
        email: inviteEmail.trim() || undefined,
        role: inviteRole,
      });
      setInviteEmail("");
      setIssuedLink(res.invite_url || res.token || null);
      if (res.email_status === "sent") {
        toast.success("Invite emailed and link generated.");
      } else if (res.email_status === "queued") {
        toast.success("Invite queued for email delivery.");
      } else if (res.email_status === "failed") {
        toast.error(res.email_error || "Invite created, but email delivery failed.");
      } else {
        toast.success("Invite created.");
      }
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Team</h1>
        <span className="font-mono text-[11px] text-muted-foreground">
          {members.length} {members.length === 1 ? "member" : "members"}
        </span>
      </div>

      <div className="rounded-lg border bg-card shadow-card">
        <div className="border-b px-4 py-3 text-sm font-semibold">Members</div>
        {membersLoading ? (
          <div className="flex flex-col gap-2 p-3">
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-9 w-full" />
          </div>
        ) : members.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-10 text-xs text-muted-foreground">
            <HugeiconsIcon icon={UserGroupIcon} className="size-4" strokeWidth={1.5} />
            No members
          </div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">User</TableHead>
                <TableHead className="h-9 text-xs">Role</TableHead>
                <TableHead className="h-9 w-14 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {members.map((m) => (
                <TableRow key={m.user_id}>
                  <TableCell className="py-2.5">
                    <div className="flex items-center gap-2.5">
                      <MediaAvatar
                        src={m.avatar_url}
                        alt={m.name || m.email || m.user_id}
                        fallback={m.name || m.email || m.user_id}
                        size="sm"
                      />
                      <div className="min-w-0">
                        <div className="truncate text-sm font-medium">{m.name || m.email || m.user_id.slice(0, 8)}</div>
                        {m.email && <div className="truncate font-mono text-[11px] text-muted-foreground">{m.email}</div>}
                      </div>
                    </div>
                  </TableCell>
                  <TableCell className="py-2.5">
                    <Select
                      value={m.role}
                      onValueChange={(role) => {
                        void updateRole
                          .mutateAsync({ userId: m.user_id, role })
                          .then(() => toast.success("Role updated."))
                          .catch((err) => toast.error(errorMessage(err)));
                      }}
                    >
                      <SelectTrigger size="sm" className="w-[130px] font-mono text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectGroup>
                          {ROLES.map((r) => (
                            <SelectItem key={r} value={r} className="font-mono text-xs">
                              {r}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  </TableCell>
                  <TableCell className="py-2.5 text-right">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label="Remove member"
                      onClick={() =>
                        setMemberToRemove({
                          id: m.user_id,
                          label: m.email || m.name || m.user_id,
                        })
                      }
                    >
                      <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </div>

      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3.5">
          <CardTitle className="text-sm">Invite member</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 py-4">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="flex flex-col gap-1.5 sm:col-span-2">
              <Label htmlFor="invite-email" className="text-xs">Email (optional)</Label>
              <Input
                id="invite-email"
                type="email"
                placeholder="member@example.com"
                value={inviteEmail}
                onChange={(e) => setInviteEmail(e.target.value)}
                className="h-8 text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Role</Label>
              <Select value={inviteRole} onValueChange={setInviteRole}>
                <SelectTrigger size="sm" className="w-full font-mono text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {ROLES.map((r) => (
                      <SelectItem key={r} value={r} className="font-mono text-xs">
                        {r}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
          </div>

          {emailActive && inviteEmail.trim() && (
            <div className="flex items-center gap-2 rounded-md border border-status-connected/25 bg-status-connected/8 px-3 py-2 text-[11.5px] text-foreground">
              <HugeiconsIcon icon={Mail01Icon} className="size-3.5 shrink-0 text-status-connected" strokeWidth={1.75} />
              <span>An invite email will be sent automatically via Resend.</span>
            </div>
          )}

          {issuedLink && (
            <div className="flex items-center justify-between gap-2 rounded-md border bg-muted/40 px-3 py-2">
              <span className="truncate font-mono text-xs text-foreground">{issuedLink}</span>
              <Button
                variant="outline"
                size="sm"
                className="h-7 shrink-0 text-[11px]"
                onClick={() => {
                  void navigator.clipboard.writeText(issuedLink);
                  toast.success("Invite link copied.");
                }}
              >
                <HugeiconsIcon icon={Copy01Icon} data-icon="inline-start" strokeWidth={1.75} />
                Copy
              </Button>
            </div>
          )}
        </CardContent>
        <CardFooter className="justify-end border-t py-3">
          <Button size="sm" loading={createInvite.isPending} onClick={() => void onInvite()}>
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Create invite
          </Button>
        </CardFooter>
      </Card>

      <div className="rounded-lg border bg-card shadow-card">
        <div className="border-b px-4 py-3 text-sm font-semibold">Pending invites</div>
        {invitesLoading ? (
          <div className="p-3">
            <Skeleton className="h-9 w-full" />
          </div>
        ) : invites.length === 0 ? (
          <div className="py-8 text-center text-xs text-muted-foreground">No pending invites</div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">Email</TableHead>
                <TableHead className="h-9 text-xs">Role</TableHead>
                <TableHead className="h-9 text-xs">Expires</TableHead>
                <TableHead className="h-9 w-36 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {invites.map((inv, idx) => {
                const hash = inv.token_hash ?? inv.hash ?? "";
                return (
                  <TableRow key={hash || String(idx)}>
                    <TableCell className="py-2 font-mono text-xs">{inv.email || "any"}</TableCell>
                    <TableCell className="py-2 font-mono text-xs">{inv.role}</TableCell>
                    <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                      {inv.expires_at ? inv.expires_at.slice(0, 16).replace("T", " ") : "—"}
                    </TableCell>
                    <TableCell className="py-2 text-right">
                      <div className="inline-flex items-center gap-1">
                        {inv.email && (
                          <Button
                            variant="outline"
                            size="sm"
                            className="h-7 text-[11px]"
                            disabled={!hash || resendInvite.isPending}
                            onClick={() => {
                              void resendInvite
                                .mutateAsync(hash)
                                .then((res) => {
                                  if (res.invite_url || res.token) {
                                    setIssuedLink(res.invite_url || res.token || null);
                                  }
                                  if (res.email_status === "sent") {
                                    toast.success("Invite email resent.");
                                  } else if (res.email_status === "queued") {
                                    toast.success("Invite email queued.");
                                  } else if (res.email_status === "failed") {
                                    toast.error(res.email_error || "Failed to resend email.");
                                  } else {
                                    toast.success("Invite link refreshed.");
                                  }
                                })
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            Resend email
                          </Button>
                        )}
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          disabled={!hash}
                          aria-label="Revoke invite"
                          onClick={() => setInviteToRevoke(hash)}
                        >
                          <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </div>

      <ConfirmDialog
        open={Boolean(memberToRemove)}
        onOpenChange={(next) => !next && setMemberToRemove(null)}
        title="Remove member"
        description={memberToRemove ? memberToRemove.label : ""}
        confirmLabel="Remove"
        destructive
        pending={removeMember.isPending}
        onConfirm={() => {
          if (!memberToRemove) return;
          void removeMember
            .mutateAsync(memberToRemove.id)
            .then(() => {
              setMemberToRemove(null);
              toast.success("Member removed.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />

      <ConfirmDialog
        open={Boolean(inviteToRevoke)}
        onOpenChange={(next) => !next && setInviteToRevoke(null)}
        title="Revoke invite"
        description={inviteToRevoke ? inviteToRevoke.slice(0, 16) : ""}
        confirmLabel="Revoke"
        destructive
        pending={revokeInvite.isPending}
        onConfirm={() => {
          if (!inviteToRevoke) return;
          void revokeInvite
            .mutateAsync(inviteToRevoke)
            .then(() => {
              setInviteToRevoke(null);
              toast.success("Invite revoked.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </FadeIn>
  );
}
