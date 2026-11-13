import { Cases } from "../components/cases";
import { Cta } from "../components/cta";
import { Features } from "../components/features";
import { Footer } from "../components/footer";
import { Hero } from "../components/hero";
import { How } from "../components/how";
import { Nav } from "../components/nav";
import { Ticker } from "../components/ticker";

export default function Home() {
  return (
    <main>
      <Nav />
      <Hero />
      <Ticker />
      <How />
      <Cases />
      <Features />
      <Cta />
      <Footer />
    </main>
  );
}
