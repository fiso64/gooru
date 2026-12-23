import type { SettingsResponse } from '$lib/api/types';

// Changing the theme swaps the app shell and with it the settings page. What the
// page shows is kept here so it comes back as it was.
export const settingsPage = $state<{
  data: SettingsResponse | null;
  scrollTop: number;
  focus: string;
}>({ data: null, scrollTop: 0, focus: '' });
