import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import PageView from "./PageView";
import "./styles.css";

// The page route serves this same shell; the client router picks the view from
// the pathname. A page route renders one page; everything else renders the board.
const PAGE_ROUTE = /^\/v\/([^/]+)\/page\/(.+)$/;
const pageMatch = PAGE_ROUTE.exec(window.location.pathname);

createRoot(document.getElementById("root") as HTMLElement).render(
  <StrictMode>
    {pageMatch ? (
      <PageView vault={decodeURIComponent(pageMatch[1])} path={decodeURIComponent(pageMatch[2])} />
    ) : (
      <App />
    )}
  </StrictMode>,
);
