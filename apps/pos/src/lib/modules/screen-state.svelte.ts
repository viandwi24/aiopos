// Which module screen is open over the sale screen (today: the kitchen screen), by module key; null when none is.
export const moduleScreen = $state<{ id: string | null }>({ id: null });

export function openModuleScreen(id: string): void {
  moduleScreen.id = id;
}

export function closeModuleScreen(): void {
  moduleScreen.id = null;
}
