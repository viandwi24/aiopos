<script lang="ts">
// The inside of the dark admin navigation (DESIGN 2.4, 3.13): wordmark, business switcher, labelled
// groups, and the account at the bottom. The same content sits in the fixed sidebar on a laptop and in the
// drawer on a phone.
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import ArrowsClockwiseIcon from "phosphor-svelte/lib/ArrowsClockwise";
import BankIcon from "phosphor-svelte/lib/Bank";
import BarcodeIcon from "phosphor-svelte/lib/Barcode";
import BooksIcon from "phosphor-svelte/lib/Books";
import CalendarCheckIcon from "phosphor-svelte/lib/CalendarCheck";
import CarrotIcon from "phosphor-svelte/lib/Carrot";
import CashRegisterIcon from "phosphor-svelte/lib/CashRegister";
import ChartLineUpIcon from "phosphor-svelte/lib/ChartLineUp";
import CookingPotIcon from "phosphor-svelte/lib/CookingPot";
import CreditCardIcon from "phosphor-svelte/lib/CreditCard";
import DatabaseIcon from "phosphor-svelte/lib/Database";
import DeviceTabletIcon from "phosphor-svelte/lib/DeviceTablet";
import DotsThreeCircleIcon from "phosphor-svelte/lib/DotsThreeCircle";
import GearSixIcon from "phosphor-svelte/lib/GearSix";
import HandbagIcon from "phosphor-svelte/lib/Handbag";
import HandCoinsIcon from "phosphor-svelte/lib/HandCoins";
import HouseIcon from "phosphor-svelte/lib/House";
import IdentificationBadgeIcon from "phosphor-svelte/lib/IdentificationBadge";
import ListMagnifyingGlassIcon from "phosphor-svelte/lib/ListMagnifyingGlass";
import MedalIcon from "phosphor-svelte/lib/Medal";
import MegaphoneIcon from "phosphor-svelte/lib/Megaphone";
import MotorcycleIcon from "phosphor-svelte/lib/Motorcycle";
import PackageIcon from "phosphor-svelte/lib/Package";
import PlugsConnectedIcon from "phosphor-svelte/lib/PlugsConnected";
import PuzzlePieceIcon from "phosphor-svelte/lib/PuzzlePiece";
import QrCodeIcon from "phosphor-svelte/lib/QrCode";
import ReceiptIcon from "phosphor-svelte/lib/Receipt";
import RulerIcon from "phosphor-svelte/lib/Ruler";
import ScalesIcon from "phosphor-svelte/lib/Scales";
import ShoppingBagIcon from "phosphor-svelte/lib/ShoppingBag";
import ShoppingCartIcon from "phosphor-svelte/lib/ShoppingCart";
import SignOutIcon from "phosphor-svelte/lib/SignOut";
import StarIcon from "phosphor-svelte/lib/Star";
import TableIcon from "phosphor-svelte/lib/Table";
import TagIcon from "phosphor-svelte/lib/Tag";
import UsersThreeIcon from "phosphor-svelte/lib/UsersThree";
import WalletIcon from "phosphor-svelte/lib/Wallet";
import WarehouseIcon from "phosphor-svelte/lib/Warehouse";
import type { Component } from "svelte";
import { messages, text } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { refundAttention } from "#lib/piti/attention.svelte.js";
import { attentionLabel, badgeText } from "#lib/piti/refunds.js";
import { modulesStore } from "#lib/platform/instance.js";
import { activeKeys } from "#lib/platform/summary.js";
import { page } from "$app/state";
import BusinessSwitcher from "./business-switcher.svelte";
import { initials, isHere, type NavIcon, navFor } from "./nav.js";

let {
  leaving = false,
  onsignout,
  onnavigate,
}: { leaving?: boolean; onsignout: () => void; onnavigate?: () => void } = $props();

const m = messages.shell;
const roles = messages.auth.menu.roles;

const icons: Record<NavIcon, Component<{ class?: string }>> = {
  home: HouseIcon,
  receipt: ReceiptIcon,
  chart: ChartLineUpIcon,
  products: PackageIcon,
  stock: WarehouseIcon,
  customers: UsersThreeIcon,
  cash: CashRegisterIcon,
  staff: IdentificationBadgeIcon,
  devices: DeviceTabletIcon,
  modules: PuzzlePieceIcon,
  tables: TableIcon,
  qrOrder: QrCodeIcon,
  recipes: CarrotIcon,
  purchasing: ShoppingCartIcon,
  kitchen: CookingPotIcon,
  attendance: CalendarCheckIcon,
  commission: HandCoinsIcon,
  accounting: BooksIcon,
  loyalty: MedalIcon,
  priceTypes: TagIcon,
  units: RulerIcon,
  imei: BarcodeIcon,
  bundles: PackageIcon,
  online: MotorcycleIcon,
  broadcast: MegaphoneIcon,
  marketplace: HandbagIcon,
  storefront: ShoppingBagIcon,
  settings: GearSixIcon,
  payments: WalletIcon,
  digitalPayments: BankIcon,
  reconcile: ScalesIcon,
  billing: CreditCardIcon,
  audit: ListMagnifyingGlassIcon,
  data: DatabaseIcon,
  integrations: PlugsConnectedIcon,
  syncReview: ArrowsClockwiseIcon,
  reviews: StarIcon,
  more: DotsThreeCircleIcon,
};

const attention = $derived(badgeText(refundAttention.count));

const groups = $derived(navFor(session.business, undefined, new Set(activeKeys(modulesStore.items))));
</script>

<div class="flex h-full flex-col gap-4 p-3">
  <p class="px-1.5 pt-1 font-wordmark text-[15px] font-semibold text-white">{text("{name}")}</p>

  {#if session.business}
    <BusinessSwitcher onchosen={onnavigate} />
  {/if}

  <nav aria-label={messages.admin.navLabel} class="grid min-h-0 gap-3 overflow-y-auto">
    {#each groups as group (group.id)}
      <div class="grid gap-0.5">
        <p class="px-2.5 pb-1 text-[11px] font-medium tracking-[0.04em] text-nav-label uppercase">{group.label}</p>
        {#each group.items as item (item.id)}
          {@const Icon = icons[item.icon]}
          {#if item.href}
            {@const here = isHere(item.href, page.url.pathname)}
            <a
              href={item.href}
              class="flex h-8 items-center gap-2.5 rounded-md px-2.5 text-[14px] outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring {here
                ? 'bg-sidebar-primary font-medium text-white'
                : 'hover:bg-sidebar-accent hover:text-white'}"
              aria-current={here ? "page" : undefined}
              data-nav={item.id}
              onclick={() => onnavigate?.()}
            >
              <Icon class="size-4 shrink-0" />{item.label}
              {#if item.id === "more" && attention}
                <Badge variant="destructive" class="ms-auto" data-testid="nav-refund-badge" aria-label={attentionLabel(refundAttention.count)} title={attentionLabel(refundAttention.count)}>{attention}</Badge>
              {/if}
            </a>
          {:else}
            <span
              class="flex h-8 cursor-default items-center gap-2.5 rounded-md px-2.5 text-[14px] text-nav-label"
              aria-disabled="true"
              title={fill(m.nav.soonTitle, { name: item.label })}
              data-nav={item.id}
            >
              <Icon class="size-4 shrink-0" />{item.label}
              <span class="ms-auto rounded-sm border border-sidebar-border px-1.5 text-[11px] leading-[18px] text-nav-text-2">{m.nav.soon}</span>
            </span>
          {/if}
        {/each}
      </div>
    {/each}
  </nav>

  <div class="mt-auto flex items-center gap-2 border-t border-nav-divider pt-3">
    {#if session.userName}
      <a
        href="/admin/profil"
        class="flex min-w-0 flex-1 items-center gap-2.5 rounded-md px-1.5 py-1 hover:bg-sidebar-accent focus-visible:outline-2 focus-visible:outline-ring"
        title={m.user.profile}
        data-testid="profile-link"
      >
        <span class="grid size-8 shrink-0 place-items-center rounded-full bg-sidebar-border text-[12px] font-semibold text-white" aria-hidden="true">
          {initials(session.userName)}
        </span>
        <span class="grid min-w-0">
          <span class="truncate text-[14px] text-white" data-testid="user-name">{session.userName}</span>
          {#if session.business}<span class="truncate text-xs text-nav-text-2">{roles[session.business.role]}</span>{/if}
        </span>
      </a>
    {/if}
    <Button
      variant="ghost"
      size="icon"
      class="ms-auto shrink-0 text-sidebar-foreground hover:bg-sidebar-accent hover:text-white"
      disabled={leaving}
      onclick={onsignout}
      aria-label={m.user.signOut}
      title={leaving ? m.user.signingOut : m.user.signOut}
    >
      <SignOutIcon aria-hidden="true" />
    </Button>
  </div>
</div>
