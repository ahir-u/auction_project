// One place to change the currency for the whole site.
export const CURRENCY = "$";

export const formatMoney = (amount) => `${CURRENCY}${amount.toLocaleString()}`;
