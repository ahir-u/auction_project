import { useEffect } from "react";
import { useMarketplaceResource } from "./useMarketplace";

export default function useAuctionCatalogue(params) {
  const resource = useMarketplaceResource(params ? `/api/auctions?${params}` : null);
  const { data, receivedAt, retry } = resource;
  useEffect(() => {
    if (!data?.items.length) return;
    const nextDeadline = Math.min(...data.items.map((item) => Date.parse(item.ends_at) - Date.parse(item.server_time)));
    const delay = receivedAt + nextDeadline - performance.now();
    const timeout = setTimeout(retry, Math.min(Math.max(delay, 250), 2_147_483_647));
    return () => clearTimeout(timeout);
  }, [data, receivedAt, retry]);
  return resource;
}
