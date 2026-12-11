import BarcodeIcon from "phosphor-svelte/lib/Barcode";
import BooksIcon from "phosphor-svelte/lib/Books";
import CalendarCheckIcon from "phosphor-svelte/lib/CalendarCheck";
import CarrotIcon from "phosphor-svelte/lib/Carrot";
import ChartBarIcon from "phosphor-svelte/lib/ChartBar";
import CookingPotIcon from "phosphor-svelte/lib/CookingPot";
import HandCoinsIcon from "phosphor-svelte/lib/HandCoins";
import KeyIcon from "phosphor-svelte/lib/Key";
import MedalIcon from "phosphor-svelte/lib/Medal";
import MegaphoneIcon from "phosphor-svelte/lib/Megaphone";
import MotorcycleIcon from "phosphor-svelte/lib/Motorcycle";
import PackageIcon from "phosphor-svelte/lib/Package";
import PuzzlePieceIcon from "phosphor-svelte/lib/PuzzlePiece";
import QrCodeIcon from "phosphor-svelte/lib/QrCode";
import RulerIcon from "phosphor-svelte/lib/Ruler";
import ShoppingBagIcon from "phosphor-svelte/lib/ShoppingBag";
import ShoppingCartIcon from "phosphor-svelte/lib/ShoppingCart";
import StorefrontIcon from "phosphor-svelte/lib/Storefront";
import TableIcon from "phosphor-svelte/lib/Table";
import TagIcon from "phosphor-svelte/lib/Tag";
import type { Component } from "svelte";
import type { IconName } from "./module-icons.js";

export const ICON_COMPONENTS: Record<IconName, Component> = {
  Books: BooksIcon,
  CalendarCheck: CalendarCheckIcon,
  Carrot: CarrotIcon,
  ChartBar: ChartBarIcon,
  CookingPot: CookingPotIcon,
  HandCoins: HandCoinsIcon,
  Key: KeyIcon,
  Medal: MedalIcon,
  Megaphone: MegaphoneIcon,
  Motorcycle: MotorcycleIcon,
  PuzzlePiece: PuzzlePieceIcon,
  QrCode: QrCodeIcon,
  ShoppingBag: ShoppingBagIcon,
  ShoppingCart: ShoppingCartIcon,
  Storefront: StorefrontIcon,
  Table: TableIcon,
  Tag: TagIcon,
  Ruler: RulerIcon,
  Barcode: BarcodeIcon,
  Package: PackageIcon,
};
