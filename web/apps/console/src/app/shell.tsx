import { type MouseEvent, useState } from "react";
import {
  ActivityIcon,
  Button,
  DatabaseIcon,
  DialogDescription,
  DialogTitle,
  MenuIcon,
  PlayCircleIcon,
  RewindIcon,
  Sheet,
  SheetContent,
  Sidebar,
  SidebarItem,
  SidebarSection,
} from "@rehearsal/ui";
import { Outlet, ScrollRestoration, useLocation, useNavigate } from "react-router";
import { PageTransition } from "./page-transition";

function Brand() {
  return (
    <div className="flex items-center gap-2.5 px-1.5 py-1">
      <span className="flex size-8 items-center justify-center rounded-lg bg-accent text-accent-foreground">
        <RewindIcon size={16} />
      </span>
      <span className="font-display font-semibold">Rehearsal</span>
    </div>
  );
}

function Navigation({ onNavigate, className }: { onNavigate?: () => void; className?: string }) {
  const { pathname } = useLocation();
  const navigate = useNavigate();

  // Kinetic UI's items are plain links. This keeps them real links, for new tabs
  // and screen readers, while ordinary clicks change the page without a reload.
  const followLink = (event: MouseEvent<HTMLElement>) => {
    const link = (event.target as Element).closest("a");
    const wantsNewTab = event.metaKey || event.ctrlKey || event.shiftKey || event.altKey;
    if (!link || link.origin !== window.location.origin || event.button !== 0 || wantsNewTab)
      return;
    event.preventDefault();
    void navigate(link.pathname);
    onNavigate?.();
  };

  return (
    <Sidebar
      header={<Brand />}
      className={`[&_a[aria-current=page]]:bg-surface-raised ${className ?? ""}`}
      onClick={followLink}
    >
      <SidebarSection title="Rehearse">
        <SidebarItem
          label="Rehearsals"
          href="/"
          icon={<PlayCircleIcon />}
          active={pathname === "/" || pathname.startsWith("/rehearsals")}
        />
        <SidebarItem
          label="Projects"
          href="/projects"
          icon={<DatabaseIcon />}
          active={pathname.startsWith("/projects")}
        />
      </SidebarSection>
      <SidebarSection title="Service">
        <SidebarItem
          label="System status"
          href="/system"
          icon={<ActivityIcon />}
          active={pathname.startsWith("/system")}
        />
      </SidebarSection>
    </Sidebar>
  );
}

export function Shell() {
  const [menuOpen, setMenuOpen] = useState(false);
  return (
    <div className="flex min-h-dvh flex-col bg-background text-sm text-foreground md:flex-row">
      <a
        href="#main"
        className="sr-only z-50 rounded-lg bg-accent px-4 py-2 text-accent-foreground focus:not-sr-only focus:fixed focus:top-3 focus:left-3"
      >
        Skip to content
      </a>
      <Navigation className="sticky top-0 hidden h-dvh shrink-0 md:flex" />
      <div className="flex h-14 items-center justify-between border-b border-border bg-surface px-3 md:hidden">
        <Brand />
        <Button
          variant="ghost"
          size="icon"
          aria-label="Open menu"
          onClick={() => setMenuOpen(true)}
        >
          <MenuIcon size={20} />
        </Button>
      </div>
      <Sheet open={menuOpen} onOpenChange={setMenuOpen}>
        <SheetContent side="left" className="w-64 gap-0 p-0">
          <DialogTitle className="sr-only">Menu</DialogTitle>
          <DialogDescription className="sr-only">Choose a page</DialogDescription>
          <Navigation className="w-full border-0" onNavigate={() => setMenuOpen(false)} />
        </SheetContent>
      </Sheet>
      <main id="main" tabIndex={-1} className="min-w-0 flex-1 p-4 outline-none md:p-8">
        <PageTransition>
          <Outlet />
        </PageTransition>
      </main>
      {/* A new page starts at the top, and the back button returns to the old place. */}
      <ScrollRestoration getKey={({ pathname }) => pathname} />
    </div>
  );
}
