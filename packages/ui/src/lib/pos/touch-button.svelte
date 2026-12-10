<script lang="ts">
// edmi Button with the cashier touch heights from DESIGN.md section 8:
// `touch` 48 (everyday), `pay` 56 (the pay button), `kiosk` 72 (self-service).
import { Button, type ButtonProps } from "../components/ui/button/index.js";
import { cn } from "../utils.js";

type Props = Omit<ButtonProps, "size"> & { touch?: "touch" | "pay" | "kiosk" };

let { touch = "touch", class: className, children, ...rest }: Props = $props();

const heights = {
  touch: "h-[48px] px-5 text-[15px] rounded-lg",
  pay: "h-[56px] px-6 text-base font-semibold rounded-lg",
  kiosk: "h-[72px] px-8 text-lg font-semibold rounded-xl",
};
</script>

<Button {...rest} data-touch={touch} class={cn(heights[touch], className)}>
  {@render children?.()}
</Button>
