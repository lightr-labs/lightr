export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly retryAfter?: number;

  constructor(
    message: string,
    status: number,
    code = "api_error",
    retryAfter?: number,
  ) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }

  get requiresTotp(): boolean {
    return (
      this.status === 401 &&
      this.message.toLowerCase().includes("totp code required")
    );
  }

  get isSetupLocked(): boolean {
    return (
      this.status === 403 &&
      this.message.toLowerCase().includes("setup already completed")
    );
  }

  get isRateLimited(): boolean {
    return this.status === 429;
  }
}

function codeFromStatus(status: number): string {
  if (status === 400) return "bad_request";
  if (status === 401) return "unauthorized";
  if (status === 403) return "forbidden";
  if (status === 404) return "not_found";
  if (status === 409) return "conflict";
  if (status === 426) return "upgrade_required";
  if (status === 429) return "rate_limited";
  if (status === 502) return "bad_gateway";
  if (status === 503) return "unconfigured";
  return "api_error";
}

export function parseApiError(
  status: number,
  body: unknown,
  headers?: Headers,
): ApiError {
  let message = `Request failed (HTTP ${status}).`;
  if (body && typeof body === "object") {
    const rec = body as Record<string, unknown>;
    if (typeof rec.error === "string" && rec.error.trim().length > 0) {
      message = rec.error.trim();
    } else if (typeof rec.message === "string" && rec.message.trim().length > 0) {
      message = rec.message.trim();
    } else if (typeof rec.reason === "string" && rec.reason.trim().length > 0) {
      message = rec.reason.trim();
    }
  } else if (typeof body === "string" && body.trim().length > 0) {
    message = body.trim();
  }

  let retryAfter: number | undefined;
  const retryHdr = headers?.get("retry-after");
  if (retryHdr) {
    const parsed = Number.parseInt(retryHdr, 10);
    if (Number.isFinite(parsed) && parsed > 0) {
      retryAfter = parsed;
    }
  }

  return new ApiError(message, status, codeFromStatus(status), retryAfter);
}

export function errorMessage(err: unknown, fallback = "Unexpected error."): string {
  if (err instanceof ApiError) return err.message;
  if (err instanceof Error && err.message.trim().length > 0) return err.message;
  return fallback;
}
