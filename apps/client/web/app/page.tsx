import { Bricolage_Grotesque } from "next/font/google"
import Link from "next/link"
import MediaPlaceholder from "@/components/landing/MediaPlaceholder"
import { dropoffLocations, pickupSpots } from "@/lib/service-area"

// Wordmark font for the "Bear Carts" logo text
const wordmark = Bricolage_Grotesque({ subsets: ["latin"], weight: "800" })

const steps = [
  {
    title: "Order your food like normal",
    body: "Order from any campus restaurant however you like: in person, online, or through an app.",
    shot: "Student placing an order at a campus restaurant counter",
  },
  {
    title: "Request a Bear Cart",
    body: "Tell us where your order is and where you are. It takes about 30 seconds.",
    shot: "Phone screen showing the robot request form",
  },
  {
    title: "Your robot brings it over",
    body: "A Bear Cart picks up your order, drives it across campus, and texts you when it arrives.",
    shot: "Student opening the robot lid outside a dorm",
  },
]

const features = [
  {
    eyebrow: "Live tracking",
    title: "Watch every turn, in real time",
    body: "Follow your robot on a live map from the moment it picks up your food to the moment it reaches you.",
    shot: "Screen recording of the live tracking map",
    kind: "video" as const,
  },
  {
    eyebrow: "Built for campus",
    title: "Safe around pedestrians",
    body: "Robots travel at walking speed, stay on sidewalks, and stop for people, bikes, and obstacles.",
    shot: "Robot pausing at a crosswalk with students",
    kind: "photo" as const,
  },
]

// TODO: replace with real numbers before launch
const stats = [
  { value: "30s", label: "To request a robot" },
  { value: `${pickupSpots.length}`, label: "Campus pickup spots" },
  { value: "15–25", label: "Minute average delivery" },
  { value: "Live", label: "Tracking on every delivery" },
]

const faqs = [
  {
    q: "Do I order my food through Bear Carts?",
    a: "No. You order from the restaurant the way you normally would. Bear Carts only handles the delivery: you tell us where to pick up your order and where to bring it.",
  },
  {
    q: "What do I need to request a robot?",
    a: "The restaurant you ordered from, the name on the order, roughly when it'll be ready, and where you want it dropped off.",
  },
  {
    q: "What if my food isn't ready when the robot gets there?",
    a: "The robot waits at the pickup spot until restaurant staff load your order, then heads your way.",
  },
  {
    q: "How do I get my food out?",
    a: "You'll get a text when the robot arrives. Use the link in the text to unlock the lid. Only you can open it.",
  },
  {
    q: "What happens if it rains?",
    a: "The robots are weatherproof and keep your food sealed. In severe weather we may pause service.",
  },
]

export default function Home() {
  return (
    <div className="min-h-screen bg-white font-sans text-gray-900">
      {/* Navigation */}
      <header className="fixed inset-x-0 top-0 z-50 border-b border-white/10 bg-black/40 backdrop-blur-md">
        <nav className="mx-auto flex h-16 max-w-7xl items-center justify-between px-4 sm:px-6 lg:px-8">
          <Link href="/" className={`${wordmark.className} text-2xl tracking-tight text-white`}>
            Bear Carts
          </Link>
          <div className="hidden items-center gap-8 text-sm font-medium text-white/80 md:flex">
            <a href="#how-it-works" className="transition-colors hover:text-white">How it works</a>
            <a href="#service-area" className="transition-colors hover:text-white">Where we deliver</a>
            <a href="#faq" className="transition-colors hover:text-white">FAQ</a>
          </div>
          <Link
            href="/login"
            className="rounded-full border border-white/40 px-5 py-2 text-sm font-semibold text-white press hover:bg-white/10"
          >
            Log in
          </Link>
        </nav>
      </header>

      {/* Hero: full-bleed background video */}
      <section className="relative flex min-h-screen items-end overflow-hidden bg-gray-950">
        {/*
          Once the hero video exists, drop it in /public/videos and replace the
          placeholder below with:

          <video
            className="absolute inset-0 h-full w-full object-cover"
            src="/videos/hero.mp4"
            poster="/videos/hero-poster.jpg"
            autoPlay muted loop playsInline
          />
        */}
        <MediaPlaceholder
          kind="video"
          dark
          label="Hero background video"
          hint="16:9 or wider, 10–20s seamless loop, no audio. Robot driving across campus at golden hour."
          className="absolute inset-0 rounded-none border-0"
        />
        <div className="absolute inset-0 bg-gradient-to-t from-black/80 via-black/30 to-transparent" />

        <div className="relative mx-auto w-full max-w-7xl px-4 pb-24 pt-32 sm:px-6 lg:px-8">
          <p className="hero-in mb-4 text-sm font-semibold uppercase tracking-widest text-brand-300">
            Now delivering at WashU
          </p>
          <h1 className="hero-in max-w-3xl text-balance text-5xl font-bold leading-[1.05] tracking-tight text-white [animation-delay:60ms] sm:text-7xl">
            You order the food. We send the robot.
          </h1>
          <p className="hero-in mt-6 max-w-xl text-pretty text-lg text-white/80 [animation-delay:140ms] sm:text-xl">
            Already ordered from a campus restaurant? Tell us where to pick it up and a Bear Cart will bring it straight to you.
          </p>
          <div className="hero-in mt-10 flex flex-wrap gap-4 [animation-delay:200ms]">
            <Link
              href="/login"
              className="rounded-full bg-brand-600 px-8 py-4 text-base font-semibold text-white press hover:bg-brand-500"
            >
              Request a robot
            </Link>
            <a
              href="#how-it-works"
              className="rounded-full border border-white/40 px-8 py-4 text-base font-semibold text-white press hover:bg-white/10"
            >
              See how it works
            </a>
          </div>
        </div>
      </section>

      {/* How it works */}
      <section id="how-it-works" className="scroll-mt-16 py-24 sm:py-32">
        <div className="mx-auto max-w-7xl px-4 sm:px-6 lg:px-8">
          <div className="max-w-2xl">
            <p className="text-sm font-semibold uppercase tracking-widest text-brand-600">How it works</p>
            <h2 className="mt-3 text-4xl font-bold tracking-tight text-balance sm:text-5xl">Your order, our wheels.</h2>
          </div>
          <div className="mt-16 grid gap-10 md:grid-cols-3">
            {steps.map((step, i) => (
              <div key={step.title}>
                <MediaPlaceholder label={`Step ${i + 1} photo`} hint={step.shot} className="aspect-[4/5]" />
                <div className="mt-6 flex items-baseline gap-3">
                  <span className="text-sm font-bold text-brand-600">0{i + 1}</span>
                  <h3 className="text-xl font-semibold">{step.title}</h3>
                </div>
                <p className="mt-2 text-gray-600">{step.body}</p>
              </div>
            ))}
          </div>
        </div>
      </section>

      {/* Feature rows, alternating image side */}
      <section className="bg-gray-50 py-24 sm:py-32">
        <div className="mx-auto max-w-7xl space-y-24 px-4 sm:space-y-32 sm:px-6 lg:px-8">
          {features.map((f, i) => (
            <div key={f.title} className="grid items-center gap-12 lg:grid-cols-2 lg:gap-20">
              <div className={i % 2 === 1 ? "lg:order-2" : ""}>
                <MediaPlaceholder kind={f.kind} label={`${f.eyebrow} ${f.kind}`} hint={f.shot} className="aspect-[4/3]" />
              </div>
              <div>
                <p className="text-sm font-semibold uppercase tracking-widest text-brand-600">{f.eyebrow}</p>
                <h3 className="mt-3 text-3xl font-bold tracking-tight sm:text-4xl">{f.title}</h3>
                <p className="mt-4 text-lg text-gray-600">{f.body}</p>
              </div>
            </div>
          ))}
        </div>
      </section>

      {/* Stats band */}
      <section className="bg-gray-950 py-20 text-white">
        <div className="mx-auto grid max-w-7xl grid-cols-2 gap-10 px-4 sm:px-6 lg:grid-cols-4 lg:px-8">
          {stats.map((s) => (
            <div key={s.label}>
              <div className="text-4xl font-bold tracking-tight tabular-nums text-brand-300 sm:text-5xl">{s.value}</div>
              <div className="mt-2 text-sm text-white/70">{s.label}</div>
            </div>
          ))}
        </div>
      </section>

      {/* Service area */}
      <section id="service-area" className="scroll-mt-16 py-24 sm:py-32">
        <div className="mx-auto grid max-w-7xl items-center gap-12 px-4 sm:px-6 lg:grid-cols-5 lg:gap-16 lg:px-8">
          <div className="lg:col-span-3">
            <MediaPlaceholder
              label="Service area map"
              hint="Campus map with pickup spots and drop-off zones highlighted in brand green"
              className="aspect-[4/3]"
            />
          </div>
          <div className="lg:col-span-2">
            <p className="text-sm font-semibold uppercase tracking-widest text-brand-600">Where we deliver</p>
            <h2 className="mt-3 text-4xl font-bold tracking-tight text-balance sm:text-5xl">From the counter to your door.</h2>

            <h3 className="mt-10 text-sm font-semibold uppercase tracking-wide text-gray-500">We pick up from</h3>
            <div className="mt-3 flex flex-wrap gap-2">
              {pickupSpots.map((spot) => (
                <span key={spot} className="rounded-full bg-brand-50 px-4 py-2 text-sm font-medium text-brand-800">
                  {spot}
                </span>
              ))}
            </div>

            <h3 className="mt-8 text-sm font-semibold uppercase tracking-wide text-gray-500">We drop off at</h3>
            <div className="mt-3 flex flex-wrap gap-2">
              {dropoffLocations.map((loc) => (
                <span key={loc.value} className="rounded-full bg-gray-900 px-4 py-2 text-sm font-medium text-white">
                  {loc.label}
                </span>
              ))}
              <span className="rounded-full border border-dashed border-gray-300 px-4 py-2 text-sm font-medium text-gray-500">
                More spots coming soon
              </span>
            </div>
          </div>
        </div>
      </section>

      {/* See it in action */}
      <section className="pb-24 sm:pb-32">
        <div className="mx-auto max-w-7xl px-4 sm:px-6 lg:px-8">
          <div className="mx-auto max-w-2xl text-center">
            <h2 className="text-4xl font-bold tracking-tight text-balance sm:text-5xl">See it in action.</h2>
            <p className="mt-4 text-lg text-gray-600">One delivery, from restaurant pickup to doorstep.</p>
          </div>
          <MediaPlaceholder
            kind="video"
            label="Feature video"
            hint="16:9, 60–90s with sound. Staff loading the robot, the trip across campus, and a student unlocking it."
            className="mt-12 aspect-video"
          />
        </div>
      </section>

      {/* FAQ */}
      <section id="faq" className="scroll-mt-16 bg-gray-50 py-24 sm:py-32">
        <div className="mx-auto max-w-3xl px-4 sm:px-6 lg:px-8">
          <h2 className="text-center text-4xl font-bold tracking-tight text-balance sm:text-5xl">Questions?</h2>
          <div className="mt-12 divide-y divide-gray-200 rounded-3xl bg-white px-6 shadow-sm sm:px-8">
            {faqs.map((f) => (
              <details key={f.q} className="group py-6">
                <summary className="flex cursor-pointer select-none list-none items-center justify-between gap-4 rounded-lg text-lg font-semibold [&::-webkit-details-marker]:hidden">
                  {f.q}
                  <span aria-hidden className="text-2xl font-light text-gray-400 transition-transform duration-200 ease-[var(--ease-out)] group-open:rotate-45">+</span>
                </summary>
                <p className="faq-answer mt-4 text-gray-600">{f.a}</p>
              </details>
            ))}
          </div>
        </div>
      </section>

      {/* Final CTA */}
      <section className="relative overflow-hidden bg-brand-800 py-24 text-white">
        <div className="mx-auto grid max-w-7xl items-center gap-12 px-4 sm:px-6 lg:grid-cols-2 lg:px-8">
          <div>
            <h2 className="text-4xl font-bold tracking-tight text-balance sm:text-5xl">Food ordered? Call a cart.</h2>
            <p className="mt-4 text-lg text-white/85">Request a robot in about 30 seconds.</p>
            <Link
              href="/login"
              className="mt-8 inline-block rounded-full bg-white px-8 py-4 font-semibold text-brand-800 press hover:bg-brand-50"
            >
              Request a robot
            </Link>
          </div>
          <MediaPlaceholder
            dark
            label="Robot cutout photo"
            hint="Robot on a transparent or plain background, 3/4 angle"
            className="aspect-[4/3]"
          />
        </div>
      </section>

      {/* Footer */}
      <footer className="bg-gray-950 py-12 text-sm text-white/60">
        <div className="mx-auto flex max-w-7xl flex-col items-center justify-between gap-6 px-4 sm:flex-row sm:px-6 lg:px-8">
          <span className={`${wordmark.className} text-lg tracking-tight text-white`}>Bear Carts</span>
          <div className="flex gap-6">
            <a href="#how-it-works" className="transition-colors hover:text-white">How it works</a>
            <a href="#service-area" className="transition-colors hover:text-white">Where we deliver</a>
            <a href="#faq" className="transition-colors hover:text-white">FAQ</a>
            <Link href="/login" className="transition-colors hover:text-white">Log in</Link>
          </div>
          <span>© {new Date().getFullYear()} Bear Carts</span>
        </div>
      </footer>
    </div>
  )
}
