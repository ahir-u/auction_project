import { useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ImagePlus, X } from "lucide-react";
import "./StartAuction.css";
import { categories } from "../../../constants/categories";
import { useCurrentSeller } from "../../../hooks/useCurrentSeller";
import { createMyAuction, tintForCategory } from "../../../services/myAuctionsStore";
import { CURRENCY, formatMoney } from "../../../utils/money";
import { formatEndDate } from "../../../utils/time";
import { resizeImageFile } from "../../../utils/image";
import AuctionCard from "../../../components/auction/AuctionCard";

const DAY = 24 * 60 * 60 * 1000;
const DURATIONS = [1, 3, 5, 7, 10];
const CONDITIONS = ["New or sealed", "Excellent", "Very good", "Good, with light wear", "Fair, shows its age"];
const SHIPPING = ["Free shipping", "Tracked shipping from $12", "Ships worldwide from $15", "Local pickup only"];

function Field({ id, label, hint, error, children }) {
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {children}
      {error ? (
        <p className="field__error" id={`${id}-error`} role="alert">{error}</p>
      ) : (
        hint && <p className="field__hint" id={`${id}-hint`}>{hint}</p>
      )}
    </div>
  );
}

export default function StartAuction() {
  const seller = useCurrentSeller();
  const navigate = useNavigate();
  const formRef = useRef(null);
  const previewRef = useRef(null);
  const openedAt = useRef(Date.now());

  const [form, setForm] = useState({
    title: "",
    category: "",
    description: "",
    condition: "Very good",
    startingBid: "",
    duration: "7",
    shipping: SHIPPING[1],
    location: seller.location,
  });
  const [photo, setPhoto] = useState(null);
  const [photoError, setPhotoError] = useState("");
  const [errors, setErrors] = useState({});
  const [submitError, setSubmitError] = useState("");
  const [attempt, setAttempt] = useState(0); // counts failed submits, to focus the first problem

  useEffect(() => {
    document.title = "Start an auction · Midas Touch";
  }, []);

  // after a failed submit, move the cursor to the first field that needs fixing
  useEffect(() => {
    if (attempt > 0) formRef.current?.querySelector('[aria-invalid="true"]')?.focus();
  }, [attempt]);

  // the preview card is only a picture of the result, so keep it out of the tab order
  useEffect(() => {
    previewRef.current?.querySelectorAll("a, button").forEach((el) => el.setAttribute("tabindex", "-1"));
  });

  const update = (key) => (e) => {
    setForm((f) => ({ ...f, [key]: e.target.value }));
    setErrors((prev) => {
      if (!prev[key]) return prev;
      const { [key]: _removed, ...rest } = prev;
      return rest;
    });
  };

  const choosePhoto = async (e) => {
    const file = e.target.files?.[0];
    e.target.value = ""; // lets you pick the same file again later
    if (!file) return;
    setPhotoError("");
    if (!file.type.startsWith("image/")) return setPhotoError("Please choose an image file.");
    if (file.size > 12 * 1024 * 1024) return setPhotoError("That photo is over 12 MB. Try a smaller one.");
    try {
      setPhoto(await resizeImageFile(file));
    } catch (err) {
      setPhotoError(err.message);
    }
  };

  const validate = () => {
    const found = {};
    const title = form.title.trim();
    if (title.length < 5) found.title = "Give it a title of at least 5 characters.";
    else if (title.length > 80) found.title = "Keep the title to 80 characters or fewer.";
    if (!form.category) found.category = "Choose a category.";
    if (form.description.trim().length < 20) found.description = "Tell buyers a little more (at least 20 characters).";
    const bid = Number(form.startingBid);
    if (!Number.isInteger(bid) || bid < 1) found.startingBid = `Enter a whole number, ${formatMoney(1)} or more.`;
    else if (bid > 100000) found.startingBid = `The starting price can be at most ${formatMoney(100000)}.`;
    if (!form.location.trim()) found.location = "Say where the item ships from.";
    return found;
  };

  const submit = (e) => {
    e.preventDefault();
    setSubmitError("");

    const found = validate();
    if (Object.keys(found).length > 0) {
      setErrors(found);
      setAttempt((n) => n + 1);
      return;
    }

    try {
      const item = createMyAuction({
        title: form.title.trim(),
        category: form.category,
        description: form.description.trim(),
        condition: form.condition,
        shipping: form.shipping,
        location: form.location.trim(),
        startingBid: Number(form.startingBid),
        endsAt: Date.now() + Number(form.duration) * DAY,
        image: photo ?? undefined,
        sellerId: seller.id,
      });
      navigate("/seller/auctions", { state: { created: item.id } });
    } catch {
      setSubmitError("We couldn't save your auction. The browser storage may be full. Try a smaller photo or none.");
    }
  };

  const endsAt = openedAt.current + Number(form.duration) * DAY;
  const preview = {
    id: "preview",
    title: form.title.trim() || "Your item's title",
    category: form.category || "other",
    currentBid: Number(form.startingBid) > 0 ? Number(form.startingBid) : 0,
    bids: 0,
    endsAt,
    tint: tintForCategory(form.category),
    image: photo ?? undefined,
  };

  const invalid = (key) => (errors[key] ? { "aria-invalid": true, "aria-describedby": `${key}-error` } : {});

  return (
    <div className="start">
      <h1 className="start__title">Start an auction</h1>
      <p className="start__lead">Tell buyers what you're selling. You can end it early from My auctions.</p>

      <div className="start__layout">
        <form className="start__form" onSubmit={submit} noValidate ref={formRef}>
          {/* ---------- about the item ---------- */}
          <section className="start__group">
            <h2>About the item</h2>

            <Field id="title" label="Title" error={errors.title} hint={`${form.title.trim().length}/80`}>
              <input id="title" type="text" maxLength={90} value={form.title} onChange={update("title")}
                placeholder="e.g. Hand-painted dragon figurine" {...invalid("title")} />
            </Field>

            <div className="field-row">
              <Field id="category" label="Category" error={errors.category}>
                <select id="category" value={form.category} onChange={update("category")} {...invalid("category")}>
                  <option value="">Choose…</option>
                  {categories.map((c) => <option key={c.id} value={c.id}>{c.label}</option>)}
                </select>
              </Field>

              <Field id="condition" label="Condition">
                <select id="condition" value={form.condition} onChange={update("condition")}>
                  {CONDITIONS.map((c) => <option key={c}>{c}</option>)}
                </select>
              </Field>
            </div>

            <Field id="description" label="Description" error={errors.description}
              hint="Mention flaws, size, age and anything a buyer would want to know. Leave a blank line to start a new paragraph.">
              <textarea id="description" rows={6} maxLength={1500} value={form.description}
                onChange={update("description")} {...invalid("description")} />
            </Field>
          </section>

          {/* ---------- photo ---------- */}
          <section className="start__group">
            <h2>Photo</h2>
            <div className="photo">
              {photo ? (
                <div className="photo__preview">
                  <img src={photo} alt="Your photo" />
                  <button type="button" onClick={() => setPhoto(null)} aria-label="Remove photo"><X size={16} /></button>
                </div>
              ) : (
                <label className="photo__add">
                  <ImagePlus size={26} aria-hidden="true" />
                  <span>Add a photo</span>
                  <input type="file" accept="image/*" onChange={choosePhoto} />
                </label>
              )}
              <p className="field__hint">JPG or PNG. We shrink it for you. Auctions with a clear photo get more bids.</p>
            </div>
            {photoError && <p className="field__error" role="alert">{photoError}</p>}
          </section>

          {/* ---------- price and time ---------- */}
          <section className="start__group">
            <h2>Price and time</h2>
            <div className="field-row">
              <Field id="startingBid" label="Starting price" error={errors.startingBid}>
                <div className="money">
                  <span aria-hidden="true">{CURRENCY}</span>
                  <input id="startingBid" type="number" inputMode="numeric" min="1" step="1"
                    value={form.startingBid} onChange={update("startingBid")} placeholder="25"
                    {...invalid("startingBid")} />
                </div>
              </Field>

              <Field id="duration" label="Duration" hint={`Ends ${formatEndDate(endsAt)}`}>
                <select id="duration" value={form.duration} onChange={update("duration")}>
                  {DURATIONS.map((d) => <option key={d} value={d}>{d} {d === 1 ? "day" : "days"}</option>)}
                </select>
              </Field>
            </div>
          </section>

          {/* ---------- shipping ---------- */}
          <section className="start__group">
            <h2>Shipping</h2>
            <div className="field-row">
              <Field id="shipping" label="Shipping">
                <select id="shipping" value={form.shipping} onChange={update("shipping")}>
                  {SHIPPING.map((s) => <option key={s}>{s}</option>)}
                </select>
              </Field>

              <Field id="location" label="Ships from" error={errors.location}>
                <input id="location" type="text" value={form.location} onChange={update("location")}
                  {...invalid("location")} />
              </Field>
            </div>
          </section>

          {submitError && <p className="field__error" role="alert">{submitError}</p>}

          <div className="start__actions">
            <button type="submit" className="start__submit">Start auction</button>
            <Link to="/seller/auctions" className="start__cancel">Cancel</Link>
          </div>
        </form>

        {/* ---------- live preview ---------- */}
        <aside className="start__preview" aria-label="Preview">
          <span className="start__previewlabel">Preview</span>
          <div ref={previewRef} aria-hidden="true">
            <AuctionCard item={preview} showBids />
          </div>
          <p>This is how your auction will look in the catalogue.</p>
        </aside>
      </div>
    </div>
  );
}
