import { Link } from "react-router-dom";
import AuctionCard from "../../../components/auction/AuctionCard";
import { formatCents } from "../../../utils/money";
import "./StartAuction.css";

function Field({ id, label, hint, children }) {
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {children}
      {hint && <p className="field__hint" id={`${id}-hint`}>{hint}</p>}
    </div>
  );
}

export default function StartAuction({ fields, listings, listing, title, price, increment, currency, durations,
  durationLabel, busy, clean, onChange, onSubmit }) {
  const preview = {
    listing: { title: title || "Choose a listing", images: listing?.images ?? [] },
    currency_code: currency,
    starting_price_cents: price,
  };

  return (
    <div className="start__layout">
      <form className="start__form" onSubmit={onSubmit}>
        <fieldset className="start__fieldset" disabled={busy}>
          {listings && (
            <section className="start__group">
              <h2>About the item</h2>
              <Field id="auction-listing" label="Listing">
                <select id="auction-listing" name="listing_id" required value={fields.listing}
                  onChange={(event) => onChange("listing", event.target.value)}>
                  <option value="">Choose a listing</option>
                  {listings.map((item) => <option key={item.id} value={item.id}>{item.title}</option>)}
                </select>
              </Field>
              <Link to="/seller/listings">Manage listings and photos</Link>
            </section>
          )}

          <section className="start__group">
            <h2>Price and time</h2>
            <div className="field-row">
              <Field id="starting-price" label="Starting price (USD)">
                <div className="money">
                  <span aria-hidden="true">$</span>
                  <input id="starting-price" type="text" required inputMode="decimal" maxLength={12}
                    value={fields.price} onChange={(event) => onChange("price", event.target.value)} />
                </div>
              </Field>
              <Field id="minimum-increment" label="Minimum increment (USD)">
                <div className="money">
                  <span aria-hidden="true">$</span>
                  <input id="minimum-increment" type="text" required inputMode="decimal" maxLength={12}
                    value={fields.increment} onChange={(event) => onChange("increment", event.target.value)} />
                </div>
              </Field>
            </div>
            <Field id="auction-duration" label="Duration" hint="The countdown starts when you publish.">
              <select id="auction-duration" name="duration_seconds" value={fields.duration} aria-describedby="auction-duration-hint"
                onChange={(event) => onChange("duration", Number(event.target.value))}>
                {!Object.hasOwn(durations, fields.duration) && <option value={fields.duration}>{durationLabel}</option>}
                {Object.entries(durations).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
              </select>
            </Field>
          </section>

          <div className="start__actions">
            <button type="submit" className="start__submit" disabled={clean}>Save draft</button>
            <Link to="/seller/auctions" className="start__cancel">Back to auctions</Link>
          </div>
        </fieldset>
      </form>

      <aside className="start__preview" aria-label="Preview auction terms">
        <h2 className="start__previewlabel">Preview auction terms</h2>
        <AuctionCard item={preview} preview />
        <p>English auction · {durationLabel}{increment !== null && ` · ${formatCents(increment, currency)} minimum increment`}</p>
      </aside>
    </div>
  );
}
