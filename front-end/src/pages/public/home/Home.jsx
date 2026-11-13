import "./Home.css";
import LiveAuctions from "./LiveAuctions";
import king from "../../../assets/king0.png";

export default function Home() {
  return (
    <main className="home">
      <section className="home-hero">
        <div className="home-hero__text">
          <h1 className="home-hero__name">Midas Touch</h1>
          <p className="home-hero__desc">
            A cozy corner for collectors. Bid on rare books, figurines, board
            games and dice, and give good finds a new home.
          </p>
        </div>

        <div className="home-hero__cat">
          <img src={king} alt="Midas Touch mascot, a cat king holding a gavel" />
        </div>
      </section>

      <LiveAuctions />
    </main>
  );
}