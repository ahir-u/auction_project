import { currentSeller } from "../constants/sellers";

// TEMPORARY: always the same mock seller. When login exists, read the logged-in user here
// (and send anyone who isn't a seller to a "become a seller" page).
export function useCurrentSeller() {
  return currentSeller;
}
