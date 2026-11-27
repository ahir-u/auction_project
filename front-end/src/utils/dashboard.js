export function hasSellerOrderAccess(user) {
  return user?.account_type === "seller" && user.seller?.membership_active &&
    (user.seller.role === "owner" || user.seller.role === "employee");
}

export function hasSellerWorkspace(user) {
  return hasSellerOrderAccess(user) && user.seller.storefront_active;
}

export function dashboardPath(user) {
  if (user?.account_type === "buyer") return "/buyer";
  return hasSellerWorkspace(user) ? "/seller/auctions" : "/account";
}

export function notificationsPath(user) {
  if (user?.account_type === "buyer") return "/buyer/notifications";
  return hasSellerWorkspace(user) ? "/seller/notifications" : "/notifications";
}
