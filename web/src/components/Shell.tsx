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
  people: <><circle cx="7" cy="8" r="3"/><circle cx="17" cy="8" r="3"/><path d="M2 20v-2a4 4 0 0 1 4-4h2a4 4 0 0 1 4 4v2m1-5a4 4 0 0 1 3-1h2a4 4 0 0 1 4 4v2"/></>,
  albums: <><rect x="3" y="3" width="18" height="18" rx="3"/><circle cx="12" cy="12" r="5"/><path d="M12 12h.01"/></>,
  calendar: <><rect x="3" y="5" width="18" height="16" rx="2"/><path d="M3 10h18M8 3v4m8-4v4m-8 7h1m6 0h1m-8 3h1"/></>,
  atlas: <><circle cx="5" cy="6" r="3"/><circle cx="19" cy="9" r="3"/><circle cx="10" cy="19" r="3"/><path d="m8 7 8 1m-10 1 3 7m3 1 5-6"/></>,
  labs: <path d="M9 3h6M10 3v6L4 19a1.5 1.5 0 0 0 1.3 2h13.4a1.5 1.5 0 0 0 1.3-2L14 9V3M8 14h8"/>,
  settings: <><path d="m9 3-1 3-3 1-2 3 2 2-1 3 2 3h3l2 3 4-1 1-3 3-1 2-3-2-2 1-3-2-3h-3l-2-3z"/><circle cx="12" cy="12" r="3"/></>,
  edit: <path d="m13 6 5 5M4 20l1-5L16 4a2 2 0 1 1 4 4L9 19z"/>,
  search: <><circle cx="10.5" cy="10.5" r="6"/><path d="m15 15 5 5"/></>,
  left: <path d="m14 6-6 6 6 6"/>,
  right: <path d="m10 6 6 6-6 6"/>,
} satisfies Record<string, ReactNode>;

export type IconName = keyof typeof glyphs;

export function Icon({ name }: { name: IconName }) {
  return <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7"
    strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{glyphs[name]}</svg>;
}

export function Brand({ href }: { href?: string }) {
  const studio = useContext(StudioMode);
  const wordmark = <><span className="brand-mark" aria-hidden="true">{studio ? ">_" : <Icon name="record" />}</span><span className="brand-name">Viewer</span></>;
  return href
    ? <a className="brand" href={href} aria-label="Viewer home">{wordmark}</a>
    : <div className="brand" aria-label="Viewer">{wordmark}</div>;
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
  const activeIndex = links.findIndex(link => link.active);
  const activeHref = links[activeIndex]?.href;
  useLayoutEffect(() => {
    const nav = navigation.current;
    if (!nav) return;
    const active = nav.querySelector<HTMLAnchorElement>('[aria-current="page"]');
    if (!active || layout !== "sidebar") {
      nav.removeAttribute("data-selection-ready");
      return;
    }
    const align = () => {
      const { top, height } = active.getBoundingClientRect();
      nav.style.setProperty("--nav-selection-y", `${top - nav.getBoundingClientRect().top}px`);
      nav.style.setProperty("--nav-selection-height", `${height}px`);
      nav.toggleAttribute("data-selection-ready", height > 0);
    };
    align();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(align);
    observer.observe(nav);
    observer.observe(active);
    return () => observer.disconnect();
  }, [activeHref, activeIndex, layout]);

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
