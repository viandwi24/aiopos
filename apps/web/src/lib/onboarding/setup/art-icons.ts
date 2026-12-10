// Phosphor components of the fallback icons, one per name used in art-keys.ts (a test checks the two lists match).

import BarcodeIcon from "phosphor-svelte/lib/Barcode";
import BasketIcon from "phosphor-svelte/lib/Basket";
import BooksIcon from "phosphor-svelte/lib/Books";
import BowlFoodIcon from "phosphor-svelte/lib/BowlFood";
import BriefcaseIcon from "phosphor-svelte/lib/Briefcase";
import CakeIcon from "phosphor-svelte/lib/Cake";
import CalendarCheckIcon from "phosphor-svelte/lib/CalendarCheck";
import CarrotIcon from "phosphor-svelte/lib/Carrot";
import ChartBarIcon from "phosphor-svelte/lib/ChartBar";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import ClipboardTextIcon from "phosphor-svelte/lib/ClipboardText";
import CoffeeIcon from "phosphor-svelte/lib/Coffee";
import CookingPotIcon from "phosphor-svelte/lib/CookingPot";
import DeviceMobileIcon from "phosphor-svelte/lib/DeviceMobile";
import DeviceTabletIcon from "phosphor-svelte/lib/DeviceTablet";
import DotsThreeOutlineIcon from "phosphor-svelte/lib/DotsThreeOutline";
import DropIcon from "phosphor-svelte/lib/Drop";
import ForkKnifeIcon from "phosphor-svelte/lib/ForkKnife";
import HandCoinsIcon from "phosphor-svelte/lib/HandCoins";
import IceCreamIcon from "phosphor-svelte/lib/IceCream";
import MedalIcon from "phosphor-svelte/lib/Medal";
import MegaphoneIcon from "phosphor-svelte/lib/Megaphone";
import MotorcycleIcon from "phosphor-svelte/lib/Motorcycle";
import PackageIcon from "phosphor-svelte/lib/Package";
import PuzzlePieceIcon from "phosphor-svelte/lib/PuzzlePiece";
import QrCodeIcon from "phosphor-svelte/lib/QrCode";
import RulerIcon from "phosphor-svelte/lib/Ruler";
import ScissorsIcon from "phosphor-svelte/lib/Scissors";
import ShoppingBagIcon from "phosphor-svelte/lib/ShoppingBag";
import ShoppingCartIcon from "phosphor-svelte/lib/ShoppingCart";
import SparkleIcon from "phosphor-svelte/lib/Sparkle";
import StorefrontIcon from "phosphor-svelte/lib/Storefront";
import TableIcon from "phosphor-svelte/lib/Table";
import TagIcon from "phosphor-svelte/lib/Tag";
import TShirtIcon from "phosphor-svelte/lib/TShirt";
import UsersThreeIcon from "phosphor-svelte/lib/UsersThree";
import WalletIcon from "phosphor-svelte/lib/Wallet";
import WrenchIcon from "phosphor-svelte/lib/Wrench";
import type { Component } from "svelte";

export const ART_ICON_COMPONENTS: Record<string, Component> = {
  Barcode: BarcodeIcon,
  Basket: BasketIcon,
  Books: BooksIcon,
  BowlFood: BowlFoodIcon,
  Briefcase: BriefcaseIcon,
  Cake: CakeIcon,
  CalendarCheck: CalendarCheckIcon,
  Carrot: CarrotIcon,
  ChartBar: ChartBarIcon,
  CheckCircle: CheckCircleIcon,
  ClipboardText: ClipboardTextIcon,
  Coffee: CoffeeIcon,
  CookingPot: CookingPotIcon,
  DeviceMobile: DeviceMobileIcon,
  DeviceTablet: DeviceTabletIcon,
  DotsThreeOutline: DotsThreeOutlineIcon,
  Drop: DropIcon,
  ForkKnife: ForkKnifeIcon,
  HandCoins: HandCoinsIcon,
  IceCream: IceCreamIcon,
  Medal: MedalIcon,
  Megaphone: MegaphoneIcon,
  Motorcycle: MotorcycleIcon,
  Package: PackageIcon,
  PuzzlePiece: PuzzlePieceIcon,
  QrCode: QrCodeIcon,
  Ruler: RulerIcon,
  Scissors: ScissorsIcon,
  ShoppingBag: ShoppingBagIcon,
  ShoppingCart: ShoppingCartIcon,
  Sparkle: SparkleIcon,
  Storefront: StorefrontIcon,
  TShirt: TShirtIcon,
  Table: TableIcon,
  Tag: TagIcon,
  UsersThree: UsersThreeIcon,
  Wallet: WalletIcon,
  Wrench: WrenchIcon,
};
