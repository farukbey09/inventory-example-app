import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";

import { api } from "../api/client";
import type { Product } from "../api/types";
import ErrorMessage from "../components/ErrorMessage";

const PAGE_SIZE = 20;

export default function ProductsPage() {
  const [products, setProducts] = useState<Product[]>([]);
  const [total, setTotal] = useState(0);
  const [offset, setOffset] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);

  const [sku, setSku] = useState("");
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [stock, setStock] = useState("0");
  const [createError, setCreateError] = useState<unknown>(null);
  const [creating, setCreating] = useState(false);

  const load = useCallback(async (nextOffset: number) => {
    setLoading(true);
    setError(null);
    try {
      const page = await api.listProducts(PAGE_SIZE, nextOffset);
      setProducts(page.items);
      setTotal(page.total);
      setOffset(page.offset);
    } catch (caught) {
      setError(caught);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load(0);
  }, [load]);

  async function create(event: FormEvent) {
    event.preventDefault();
    setCreateError(null);
    setCreating(true);

    try {
      await api.createProduct({
        sku,
        name,
        description,
        // The input is a string; the API expects a number, and an empty field
        // should mean zero rather than NaN.
        stock: Number.parseInt(stock, 10) || 0,
      });
      setSku("");
      setName("");
      setDescription("");
      setStock("0");
      await load(0);
    } catch (caught) {
      setCreateError(caught);
    } finally {
      setCreating(false);
    }
  }

  async function remove(product: Product) {
    if (
      !window.confirm(
        `Delete ${product.sku}? Its movement history goes with it.`,
      )
    ) {
      return;
    }

    try {
      await api.deleteProduct(product.id);
      // Reload rather than splicing locally: the page count changes too.
      await load(offset);
    } catch (caught) {
      setError(caught);
    }
  }

  return (
    <div className="stack">
      <section className="card">
        <h2>Add a product</h2>
        <ErrorMessage error={createError} />
        <form className="grid-form" onSubmit={create}>
          <label>
            SKU
            <input
              value={sku}
              onChange={(e) => setSku(e.target.value)}
              placeholder="WIDGET-1"
              required
            />
            <span className="hint">Letters, digits, hyphen, underscore.</span>
          </label>
          <label>
            Name
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Blue widget"
              required
            />
          </label>
          <label>
            Initial stock
            <input
              type="number"
              min="0"
              value={stock}
              onChange={(e) => setStock(e.target.value)}
            />
          </label>
          <label className="span-2">
            Description
            <input
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />
          </label>
          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={creating}>
              {creating ? "Saving…" : "Add product"}
            </button>
          </div>
        </form>
      </section>

      <section className="card">
        <div className="card-header">
          <h2>Products</h2>
          <span className="muted">{total} total</span>
        </div>

        <ErrorMessage error={error} />

        {loading ? (
          <p className="muted">Loading…</p>
        ) : products.length === 0 ? (
          <p className="muted">No products yet. Add the first one above.</p>
        ) : (
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>SKU</th>
                  <th>Name</th>
                  <th className="num">Stock</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {products.map((product) => (
                  <tr key={product.id}>
                    <td>
                      <Link to={`/products/${product.id}`} className="mono">
                        {product.sku}
                      </Link>
                    </td>
                    <td>
                      {product.name}
                      {product.description && (
                        <div className="muted small">{product.description}</div>
                      )}
                    </td>
                    <td className="num">
                      <span
                        className={product.stock === 0 ? "badge warn" : "badge"}
                      >
                        {product.stock}
                      </span>
                    </td>
                    <td className="row-actions">
                      <Link
                        to={`/products/${product.id}`}
                        className="btn btn-small"
                      >
                        Open
                      </Link>
                      <button
                        type="button"
                        className="btn btn-small btn-danger"
                        onClick={() => void remove(product)}
                      >
                        Delete
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}

        {total > PAGE_SIZE && (
          <div className="pager">
            <button
              type="button"
              className="btn btn-small"
              disabled={offset === 0}
              onClick={() => void load(Math.max(0, offset - PAGE_SIZE))}
            >
              Previous
            </button>
            <span className="muted small">
              {offset + 1}–{Math.min(offset + PAGE_SIZE, total)} of {total}
            </span>
            <button
              type="button"
              className="btn btn-small"
              disabled={offset + PAGE_SIZE >= total}
              onClick={() => void load(offset + PAGE_SIZE)}
            >
              Next
            </button>
          </div>
        )}
      </section>
    </div>
  );
}
