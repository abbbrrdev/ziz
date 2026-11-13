import { Cta } from "../components/cta";
import { Faq } from "../components/faq";
import { Features } from "../components/features";
import { Footer } from "../components/footer";
import { Hero } from "../components/hero";
import { How } from "../components/how";
import { Nav } from "../components/nav";
import { Safety } from "../components/safety";

export default function Home() {
  return (
    <main>
      <Nav />
      <Hero />
      <Features />
      <How />
      <Safety />
      <Faq />
      <Cta />
      <Footer />
    </main>
  );
}
