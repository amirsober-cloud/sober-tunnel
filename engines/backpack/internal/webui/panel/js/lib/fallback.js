// The API is the authority; missing metadata is not permission to offer every
// transport. Keep incompatible existing values visible so they can be removed.
export const fallbackChoices = (settings, primary) => settings.fallbackOptions?.[primary] || [];
export const fallbackCapable = (settings, primary) => fallbackChoices(settings, primary).length > 0 || (settings.fallbackTransports || []).length > 0;
export function availableFallbacks(settings, primary, selected) {
  return fallbackChoices(settings, primary).filter(value => value !== primary && !selected.includes(value));
}
