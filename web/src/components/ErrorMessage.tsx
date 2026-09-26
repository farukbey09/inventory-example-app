import { ApiError } from "../api/client";

/**
 * Turns any thrown value into something worth showing. Unknown errors get a
 * generic line rather than leaking a stack trace into the UI.
 */
export function describeError(error: unknown): string {
  if (error instanceof ApiError) {
    return error.field ? `${error.field}: ${error.message}` : error.message;
  }
  if (error instanceof Error) {
    return error.message;
  }
  return "Something went wrong";
}

export default function ErrorMessage({ error }: { error: unknown }) {
  if (!error) return null;
  return <p className="alert alert-error">{describeError(error)}</p>;
}
