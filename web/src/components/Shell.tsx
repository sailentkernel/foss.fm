import { useContext, useLayoutEffect, useRef } from "react";
import type { CSSProperties, ReactNode } from "react";
import type { Season } from "../themes";
import { SeasonalCorners } from "./SeasonalDecor";
import { StudioMode } from "./Preferences";

const glyphs = {
  record: <><circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="2.5"/><path d="M6.5 12A5.5 5.5 0 0 1 12 6.5m0 11a5.5 5.5 0 0 0 5.5-5.5"/></>,
  overview: <><rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/></>,
  history: <><path d="M3 11a9 9 0 1 1 2 7M3 5v6h6M12 7v5l4 2"/></>,
  artists: <><circle cx="9" cy="7" r="3"/><path d="M2 21v-2a5 5 0 0 1 5-5h4a5 5 0 0 1 5 5v2M16 4a3 3 0 0 1 0 6m2 4a5 5 0 0 1 4 5v2"/></>,
  albums: <><rect x="3" y="3" width="18" height="18" rx="3"/><circle cx="12" cy="12" r="5"/><path d="M12 12h.01"/></>,
  calendar: <><rect x="3" y="5" width="18" height="16" rx="2"/><path d="M3 10h18M8 3v4m8-4v4m-8 7h1m6 0h1m-8 3h1"/></>,
  atlas: <><circle cx="5" cy="6" r="3"/><circle cx="19" cy="9" r="3"/><circle cx="10" cy="19" r="3"/><path d="m8 7 8 1m-10 1 3 7m3 1 5-6"/></>,
  labs: <path d="M9 3h6M10 3v6L4 19a1.5 1.5 0 0 0 1.3 2h13.4a1.5 1.5 0 0 0 1.3-2L14 9V3M8 14h8"/>,
  settings: <><path d="m9 3-1 3-3 1-2 3 2 2-1 3 2 3h3l2 3 4-1 1-3 3-1 2-3-2-2 1-3-2-3h-3l-2-3z"/><circle cx="12" cy="12" r="3"/></>,
  edit: <path d="m13 6 5 5M4 20l1-5L16 4a2 2 0 1 1 4 4L9 19z"/>,
  search: <><circle cx="10.5" cy="10.5" r="6"/><path d="m15 15 5 5"/></>,
  left: <path d="m14 6-6 6 6 6"/>,
  right: <path d="m10 6 6 6-6 6"/>,
  close: <path d="m6 6 12 12M18 6 6 18"/>,
  info: <><circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-8h.01"/></>,
  eye: <><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z"/><circle cx="12" cy="12" r="3"/></>,
  eyeOff: <><path d="M10 5.2c.65-.13 1.32-.2 2-.2 6.5 0 10 7 10 7a18 18 0 0 1-3 3.8M6.5 6.5A19 19 0 0 0 2 12s3.5 7 10 7a10 10 0 0 0 4.6-1.1M3 3l18 18"/></>,
  copy: <><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/></>,
  trash: <path d="M3 6h18M9 6V3h6v3m4 0-1 14H6L5 6m5 4v6m4-6v6"/>,
  lock: <><rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/></>,
  play: <path d="m9 5 11 7-11 7z"/>,
  pause: <path d="M9 5v14m6-14v14"/>,
  check: <path d="m5 12 4 4L19 6"/>,
} satisfies Record<string, ReactNode>;

export type IconName = keyof typeof glyphs;

export function Icon({ name }: { name: IconName }) {
  return <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7"
    strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{glyphs[name]}</svg>;
}

export function Brand({ href }: { href?: string }) {
  const wordmark = <><span className="brand-mark" aria-hidden="true">
    <span className="brand-record"><Icon name="record" /></span><span className="brand-terminal">{">_"}</span>
  </span><span className="brand-name">foss.fm</span></>;
  return href
    ? <a className="brand" href={href} aria-label="foss.fm home">{wordmark}</a>
    : <div className="brand" aria-label="foss.fm">{wordmark}</div>;
}

type NavLink = { label: string; href: string; icon: IconName; active?: boolean };

export function Shell({ links, footer, children, layout = "sidebar", navigationColors, season, home = "#overview",
  navLabel = "Main navigation", pageClass = "", skipLabel = "Skip to listening" }: {
  links: NavLink[];
  footer?: ReactNode;
  children: ReactNode;
  layout?: string;
  navigationColors?: Record<`--nav-${string}`, string>;
  season?: Season;
  home?: string;
  navLabel?: string;
  pageClass?: string;
  skipLabel?: string;
}) {
  const studio = useContext(StudioMode);
  const navigation = useRef<HTMLElement>(null);
  const activeHref = links.find(link => link.active)?.href;
  useLayoutEffect(() => {
    const nav = navigation.current;
    if (!nav) return;
    const active = nav.querySelector<HTMLAnchorElement>('[aria-current="page"]');
    if (!active) {
      nav.removeAttribute("data-selection-ready");
      return;
    }
    const align = () => {
      const tab = active.getBoundingClientRect();
      const rail = nav.getBoundingClientRect();
      if (nav.scrollWidth > nav.clientWidth) {
        const left = rail.left + nav.clientLeft;
        const right = left + nav.clientWidth;
        if (tab.left < left) nav.scrollLeft += tab.left - left;
        else if (tab.right > right) nav.scrollLeft += tab.right - right;
      }
      nav.style.setProperty("--nav-selection-y", `${tab.top - rail.top}px`);
      nav.style.setProperty("--nav-selection-height", `${tab.height}px`);
      nav.toggleAttribute("data-selection-ready", layout === "sidebar" && tab.height > 0);
    };
    align();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(align);
    observer.observe(nav);
    observer.observe(active);
    return () => observer.disconnect();
  }, [activeHref, layout]);

  return <div className="app-shell" data-layout={layout} style={navigationColors as CSSProperties}>
    <SeasonalCorners season={season} />
    <a className="skip" href="#main" onClick={(event) => {
      event.preventDefault();
      const main = document.getElementById("main");
      main?.focus();
      main?.scrollIntoView?.();
    }}>{skipLabel}</a>
    <aside className="sidebar" aria-label="Application navigation">
      <Brand href={home} />
      <nav ref={navigation} className="navigation" aria-label={navLabel}>
        {links.map(({ label, href, icon, active }) =>
          <a className="nav-link" key={href} href={href} aria-current={active ? "page" : undefined}>
            {!studio && <span className="nav-icon"><Icon name={icon} /></span>}<span>{label}</span>
          </a>)}
      </nav>
      {footer && <div className="sidebar-bottom">{footer}</div>}
    </aside>
    <main id="main" tabIndex={-1} className={"workspace " + pageClass}>{children}</main>
  </div>;
}

export function PageHeading({ title, subtitle, children }: { title: string; subtitle?: string; children?: ReactNode }) {
  return <header className="page-heading">
    <div><h1>{title}</h1>{subtitle && <p>{subtitle}</p>}</div>
    {children}
  </header>;
}
