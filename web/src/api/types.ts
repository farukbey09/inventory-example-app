export interface Identity {
  id: string;
  email: string;
  name: string;
}

export interface Session {
  access_token: string;
  token_type: string;
  expires_at: string;
  expires_in: number;
  user: Identity;
}

export interface Product {
  id: string;
  sku: string;
  name: string;
  description: string;
  stock: number;
  created_at: string;
  updated_at: string;
}

export type MovementKind = "in" | "out";

export interface StockMovement {
  id: string;
  product_id: string;
  kind: MovementKind;
  quantity: number;
  stock_after: number;
  note: string;
  actor_id: string;
  created_at: string;
}

export interface Page<T> {
  items: T[];
  total: number;
  limit: number;
  offset: number;
}

export interface CreateProductInput {
  sku: string;
  name: string;
  description: string;
  stock: number;
}

/** Only the fields the API allows changing — stock moves through a movement. */
export interface UpdateProductInput {
  sku?: string;
  name?: string;
  description?: string;
}

export interface MovementInput {
  kind: MovementKind;
  quantity: number;
  note: string;
}
