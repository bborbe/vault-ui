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

  const hold = page.hold;
  const holdPR = hold?.pr_url && /^https?:\/\//.test(hold.pr_url) ? hold.pr_url : null;

  return (
    <main className="page-view">
      <div className="page-header">
        <h1 className="page-title">{page.title}</h1>
        <a
          className="obsidian-link"
          href={page.obsidian_url}
          title="Open in Obsidian"
          aria-label="Open in Obsidian"
        >
          ↗
        </a>
      </div>
      {hold && (
        <div
          className="page-hold hold-reason"
          data-reason={hold.reason}
          title={hold.summary ?? `held: ${hold.reason}`}
        >
          <span className="hold-reason-label">{hold.label}</span>
          {hold.summary && <> <span className="hold-reason-summary">{hold.summary}</span></>}
          {holdPR && (
            <>
              {" "}
              <a className="hold-reason-pr" href={holdPR} target="_blank" rel="noopener">
                PR
              </a>
            </>
          )}
        </div>
      )}
      <div dangerouslySetInnerHTML={{ __html: page.body }} />
      <section className="backlinks">
        <h2>Backlinks</h2>
        <ul>
          {page.backlinks.map((backlink) => (
            <li key={backlink.url}>
              <a href={backlink.url}>{backlink.name}</a>
            </li>
          ))}
        </ul>
      </section>
    </main>
  );
}
