<script lang="ts">
import "../app.css";
import { setModuleRegistry } from "@pos/ui/modules";
import { Toaster } from "@pos/ui/ui/sonner";
import { registry } from "#lib/modules.js";
import type { LayoutProps } from "./$types";

let { children }: LayoutProps = $props();

setModuleRegistry(registry);
</script>

{@render children()}
<Toaster position="top-center" />
