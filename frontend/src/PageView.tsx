import { useEffect, useState } from "react";
import { PAGE_URL } from "./api";
import type { PageResponse } from "./types";

interface PageViewProps {
  vault: string;
  path: string;
}

// PageView renders one vault page from the page-content endpoint. It is the
// only raw-HTML sink in the app: the body is the vault-markdown renderer's
// trusted output, never raw markdown.
export default function PageView({ vault, path }: PageViewProps) {
  const [page, setPage] = useState<PageResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    fetch(PAGE_URL(vault, path), { signal: controller.signal })
      .then((resp) => {
        if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
        return resp.json() as Promise<PageResponse>;
      })
      .then(setPage)
      .catch((err: unknown) => {
        if (err instanceof Error && err.name !== "AbortError") setError(err.message);
      });
    return () => controller.abort();
  }, [vault, path]);

  if (error !== null) return <p className="err">Could not read the page: {error}</p>;
  if (page === null) return <p className="subtitle">Loading…</p>;

  return (
    <main className="page-view">
      <div className="page-header">
        <h1 className="page-title">{page.title}</h1>
      </div>
      <div dangerouslySetInnerHTML={{ __html: page.body }} />
    </main>
  );
}
