/**
 * OpenAPI 3.1 TypeScript types aligned 1:1 with engine/api/public.go and Phase 2 auth handlers.
 * When a live engine instance is running, refresh full route types with:
 *   LIGHTR_OPENAPI_URL=https://api.example.com/v1/openapi.json npm run api:gen
 */

export interface components {
  schemas: {
    ErrorResponse: {
      error: string;
    };
    HealthResponse: {
      ok: boolean;
    };
    SystemInfo: {
      version: string;
      hostname: string;
      uptime_sec: number;
      go_version: string;
    };
    AuthStatus: {
      initialized: boolean;
      can_migrate: boolean;
      can_recover: boolean;
      mode: string;
    };
    PublicAuthProvider: {
      key: string;
      label: string;
    };
    AuthCapabilities: {
      initialized: boolean;
      mode: string;
      password_login: boolean;
      passkeys: boolean;
      providers: components["schemas"]["PublicAuthProvider"][];
      edition?: string;
      features?: Record<string, boolean>;
    };
    UserDTO: {
      id: string;
      email: string;
      username?: string;
      name: string;
      role: string;
      totp_enabled?: boolean;
      password_enabled?: boolean;
      disabled?: boolean;
      created_at?: string;
      updated_at?: string;
    };
    OrgDTO: {
      id: string;
      name: string;
      slug: string;
      role?: string;
      created_at?: string;
      updated_at?: string;
    };
    ProjectDTO: {
      id: string;
      org_id: string;
      name: string;
      network: string;
      created_at?: string;
      updated_at?: string;
    };
    SetupRequest: {
      email: string;
      username: string;
      name: string;
      password: string;
      org_name: string;
      org_slug: string;
      project_name: string;
    };
    SetupResponse: {
      user: components["schemas"]["UserDTO"];
      org: components["schemas"]["OrgDTO"];
      project: components["schemas"]["ProjectDTO"];
    };
    LoginRequest: {
      login: string;
      password: string;
      totp_code?: string;
      recovery_code?: string;
    };
    AuthSessionResponse: {
      user: components["schemas"]["UserDTO"];
      active_org_id: string;
    };
    PrincipalDTO: {
      id?: string;
      email?: string;
      username?: string;
      name?: string;
      role: string;
      key_id?: string;
      totp_enabled?: boolean;
      password_enabled?: boolean;
    };
    PasskeyLoginOptions: {
      challenge: string;
      rpId: string;
      origin: string;
    };
    PasskeyLoginVerify: {
      challenge: string;
      credential_id: string;
      client_data_json: string;
      auth_data: string;
      signature: string;
    };
    OAuthStartResponse: {
      auth_url: string;
      state: string;
      callback_url: string;
    };
    OAuthCallbackRequest: {
      code: string;
      state: string;
    };
    HandshakeResult: {
      allowed: boolean;
      lock_state?: string;
      reason?: string;
      requested_version?: string;
      backend_version: string;
      capability_version: string;
      gate_mode: string;
      allowed_versions: string[];
      min_version?: string;
      paired_frontend?: string;
      sync_status: string;
      transition_active: boolean;
      manual_only: boolean;
      edition?: string;
      features?: Record<string, boolean>;
    };
    Pagination: {
      total: number;
      page: number;
      limit: number;
      has_more: boolean;
      sort: string;
      order: string;
    };
  };
}

export interface paths {
  "/healthz": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["HealthResponse"] } };
      };
    };
  };
  "/v1/system/info": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["SystemInfo"] } };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/status": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["AuthStatus"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/capabilities": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["AuthCapabilities"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/me": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["PrincipalDTO"] } };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/setup": {
    post: {
      requestBody: { content: { "application/json": components["schemas"]["SetupRequest"] } };
      responses: {
        201: { content: { "application/json": components["schemas"]["SetupResponse"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
        409: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/login": {
    post: {
      requestBody: { content: { "application/json": components["schemas"]["LoginRequest"] } };
      responses: {
        200: { content: { "application/json": components["schemas"]["AuthSessionResponse"] } };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
        429: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/logout": {
    post: {
      responses: {
        204: { content: never };
      };
    };
  };
  "/v1/auth/passkey/login/options": {
    post: {
      responses: {
        200: { content: { "application/json": components["schemas"]["PasskeyLoginOptions"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/passkey/login/verify": {
    post: {
      requestBody: { content: { "application/json": components["schemas"]["PasskeyLoginVerify"] } };
      responses: {
        200: { content: { "application/json": components["schemas"]["AuthSessionResponse"] } };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/oauth/{kind}/start": {
    post: {
      parameters: { path: { kind: string } };
      responses: {
        200: { content: { "application/json": components["schemas"]["OAuthStartResponse"] } };
        404: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/oauth/{kind}/callback": {
    post: {
      parameters: { path: { kind: string } };
      requestBody: { content: { "application/json": components["schemas"]["OAuthCallbackRequest"] } };
      responses: {
        200: { content: { "application/json": components["schemas"]["AuthSessionResponse"] } };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/release/handshake": {
    get: {
      parameters: { query?: { frontend_version?: string } };
      responses: {
        200: { content: { "application/json": components["schemas"]["HandshakeResult"] } };
      };
    };
  };
}

export type operations = Record<string, never>;
