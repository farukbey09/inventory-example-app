import type {
  CreateProductInput,
  Identity,
  MovementInput,
  Page,
  Product,
  Session,
  StockMovement,
  UpdateProductInput,
} from "./types";

/**
 * ApiError carries the status and, when the server sent one, the field that was
 * rejected — so a form can highlight the input instead of only showing a message.
 */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly field?: string,
  ) {
    super(message);
    this.name = "ApiError";
  }

  /** True when the failure is worth retrying rather than correcting. */
  get isTransient(): boolean {
    return this.status >= 500 || this.status === 0;
  }
}

interface ErrorBody {
  error?: string;
  field?: string;
}

/** Set by AuthProvider; kept here so every request picks it up automatically. */
let authToken: string | null = null;

export function setAuthToken(token: string | null): void {
  authToken = token;
}

/**
 * onUnauthorized is called when the server rejects our token, which happens
 * normally once the 15-minute TTL lapses. AuthProvider uses it to sign the user
 * out instead of leaving the UI in a state where every action fails.
 */
let onUnauthorized: (() => void) | null = null;

export function setUnauthorizedHandler(handler: (() => void) | null): void {
  onUnauthorized = handler;
}

const BASE = "/api";

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
): Promise<T> {
  const headers: Record<string, string> = {};
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
  }
  if (authToken) {
    headers["Authorization"] = `Bearer ${authToken}`;
  }

  let response: Response;
  try {
    response = await fetch(`${BASE}${path}`, {
      method,
      headers,
      body: body === undefined ? null : JSON.stringify(body),
    });
  } catch (cause) {
    // fetch only rejects on a network-level failure; status codes resolve.
    throw new ApiError(0, "Cannot reach the server. Is it running?");
  }

  if (response.status === 204) {
    return undefined as T;
  }

  if (!response.ok) {
    const parsed = await safeJson<ErrorBody>(response);

    if (response.status === 401) {
      onUnauthorized?.();
    }

    throw new ApiError(
      response.status,
      parsed?.error ?? `Request failed with status ${response.status}`,
      parsed?.field || undefined,
    );
  }

  return (await response.json()) as T;
}

async function safeJson<T>(response: Response): Promise<T | null> {
  try {
    return (await response.json()) as T;
  } catch {
    // A proxy error page or an empty body — nothing to extract.
    return null;
  }
}

export const api = {
  register(email: string, name: string, password: string): Promise<Session> {
    return request<Session>("POST", "/auth/register", { email, name, password });
  },

  login(email: string, password: string): Promise<Session> {
    return request<Session>("POST", "/auth/login", { email, password });
  },

  me(): Promise<Identity> {
    return request<Identity>("GET", "/auth/me");
  },

  listProducts(limit = 20, offset = 0): Promise<Page<Product>> {
    return request<Page<Product>>(
      "GET",
      `/products?limit=${limit}&offset=${offset}`,
    );
  },

  getProduct(id: string): Promise<Product> {
    return request<Product>("GET", `/products/${id}`);
  },

  createProduct(input: CreateProductInput): Promise<Product> {
    return request<Product>("POST", "/products", input);
  },

  updateProduct(id: string, input: UpdateProductInput): Promise<Product> {
    return request<Product>("PATCH", `/products/${id}`, input);
  },

  deleteProduct(id: string): Promise<void> {
    return request<void>("DELETE", `/products/${id}`);
  },

  recordMovement(id: string, input: MovementInput): Promise<StockMovement> {
    return request<StockMovement>("POST", `/products/${id}/movements`, input);
  },

  listMovements(id: string, limit = 50): Promise<Page<StockMovement>> {
    return request<Page<StockMovement>>(
      "GET",
      `/products/${id}/movements?limit=${limit}`,
    );
  },
};
