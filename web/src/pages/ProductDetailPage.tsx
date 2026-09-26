import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Link, useParams } from "react-router-dom";

import { api } from "../api/client";
import type { MovementKind, Product, StockMovement } from "../api/types";
import ErrorMessage from "../components/ErrorMessage";

export default function ProductDetailPage() {
  const { id } = useParams<{ id: string }>();

  const [product, setProduct] = useState<Product | null>(null);
  const [movements, setMovements] = useState<StockMovement[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);

  const [kind, setKind] = useState<MovementKind>("in");
  const [quantity, setQuantity] = useState("1");
  const [note, setNote] = useState("");
  const [movementError, setMovementError] = useState<unknown>(null);
  const [recording, setRecording] = useState(false);

  const [editing, setEditing] = useState(false);
  const [editName, setEditName] = useState("");
  const [editSku, setEditSku] = useState("");
  const [editDescription, setEditDescription] = useState("");
  const [editError, setEditError] = useState<unknown>(null);

  const load = useCallback(async (productId: string) => {
    setLoading(true);
    setError(null);
    try {
      // Both calls are independent, so run them together rather than in series.
      const [loaded, history] = await Promise.all([
        api.getProduct(productId),
        api.listMovements(productId),
      ]);
      setProduct(loaded);
      setMovements(history.items);
      setEditName(loaded.name);
      setEditSku(loaded.sku);
      setEditDescription(loaded.description);
    } catch (caught) {
      setError(caught);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (id) void load(id);
  }, [id, load]);

  async function record(event: FormEvent) {
    event.preventDefault();
    if (!id) return;

    setMovementError(null);
    setRecording(true);

    try {
      await api.recordMovement(id, {
        kind,
        quantity: Number.parseInt(quantity, 10) || 0,
        note,
      });
      setNote("");
      setQuantity("1");
      await load(id);
    } catch (caught) {
      setMovementError(caught);
    } finally {
      setRecording(false);
    }
  }

  async function saveEdits(event: FormEvent) {
    event.preventDefault();
    if (!id || !product) return;

    setEditError(null);

    // Send only what changed: the API treats an omitted field as "leave alone",
    // and sending everything would overwrite a value someone else just changed.
    const patch: Record<string, string> = {};
    if (editName !== product.name) patch["name"] = editName;
    if (editSku !== product.sku) patch["sku"] = editSku;
    if (editDescription !== product.description) {
      patch["description"] = editDescription;
    }

    if (Object.keys(patch).length === 0) {
      setEditing(false);
      return;
    }

    try {
      await api.updateProduct(id, patch);
      setEditing(false);
      await load(id);
    } catch (caught) {
      setEditError(caught);
    }
  }

  if (loading) {
    return <p className="muted">Loading…</p>;
  }

  if (!product) {
    return (
      <div className="stack">
        <ErrorMessage error={error} />
        <Link to="/products" className="btn btn-small">
          Back to products
        </Link>
      </div>
    );
  }

  return (
    <div className="stack">
      <Link to="/products" className="back-link">
        ← Products
      </Link>

      <section className="card">
        <div className="card-header">
          <div>
            <h2 className="mono">{product.sku}</h2>
            <p className="muted">{product.name}</p>
          </div>
          <div className="stock-display">
            <span className="stock-number">{product.stock}</span>
            <span className="muted small">in stock</span>
          </div>
        </div>

        <ErrorMessage error={error} />

        {editing ? (
          <form className="grid-form" onSubmit={saveEdits}>
            <ErrorMessage error={editError} />
            <label>
              SKU
              <input value={editSku} onChange={(e) => setEditSku(e.target.value)} />
            </label>
            <label>
              Name
              <input
                value={editName}
                onChange={(e) => setEditName(e.target.value)}
              />
            </label>
            <label className="span-2">
              Description
              <input
                value={editDescription}
                onChange={(e) => setEditDescription(e.target.value)}
              />
            </label>
            <div className="form-actions">
              <button type="submit" className="btn btn-primary">
                Save
              </button>
              <button
                type="button"
                className="btn btn-ghost"
                onClick={() => {
                  setEditing(false);
                  setEditError(null);
                  setEditName(product.name);
                  setEditSku(product.sku);
                  setEditDescription(product.description);
                }}
              >
                Cancel
              </button>
            </div>
          </form>
        ) : (
          <>
            {product.description && <p>{product.description}</p>}
            <p className="muted small">
              Stock changes only through a movement, so the history below always
              explains the current number.
            </p>
            <button
              type="button"
              className="btn btn-small"
              onClick={() => setEditing(true)}
            >
              Edit details
            </button>
          </>
        )}
      </section>

      <section className="card">
        <h2>Record a movement</h2>
        <ErrorMessage error={movementError} />
        <form className="grid-form" onSubmit={record}>
          <label>
            Direction
            <select
              value={kind}
              onChange={(e) => setKind(e.target.value as MovementKind)}
            >
              <option value="in">In — goods received</option>
              <option value="out">Out — goods shipped</option>
            </select>
          </label>
          <label>
            Quantity
            <input
              type="number"
              min="1"
              value={quantity}
              onChange={(e) => setQuantity(e.target.value)}
              required
            />
          </label>
          <label className="span-2">
            Note
            <input
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="Optional — e.g. delivery #42"
            />
          </label>
          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={recording}>
              {recording ? "Recording…" : "Record movement"}
            </button>
          </div>
        </form>
      </section>

      <section className="card">
        <div className="card-header">
          <h2>History</h2>
          <span className="muted">{movements.length} movements</span>
        </div>

        {movements.length === 0 ? (
          <p className="muted">No movements yet.</p>
        ) : (
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>When</th>
                  <th>Direction</th>
                  <th className="num">Quantity</th>
                  <th className="num">Stock after</th>
                  <th>Note</th>
                </tr>
              </thead>
              <tbody>
                {movements.map((movement) => (
                  <tr key={movement.id}>
                    <td className="muted small">
                      {new Date(movement.created_at).toLocaleString()}
                    </td>
                    <td>
                      <span
                        className={
                          movement.kind === "in"
                            ? "badge badge-in"
                            : "badge badge-out"
                        }
                      >
                        {movement.kind}
                      </span>
                    </td>
                    <td className="num">
                      {movement.kind === "in" ? "+" : "−"}
                      {movement.quantity}
                    </td>
                    <td className="num mono">{movement.stock_after}</td>
                    <td className="muted small">{movement.note || "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}
