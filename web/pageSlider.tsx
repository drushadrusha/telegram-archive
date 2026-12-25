import { Component, createContext, createRef, type ReactNode } from "react";

// Adapted from Web K's slideNavigation (components/transition.ts) and
// _slider.scss. Keep the departing page mounted only until the slide ends.
export const DepartingPage = createContext(false);

type Page = { name: string; depth: number; children: ReactNode };
type State = { current: Page; previous: Page | null };

export class PageSlider extends Component<Page, State> {
  state: State = { current: this.props, previous: null };
  private container = createRef<HTMLDivElement>();

  static getDerivedStateFromProps(current: Page, state: State): State {
    return {
      current,
      previous:
        current.name === state.current.name ? state.previous : state.current,
    };
  }

  componentDidUpdate(_: Page, before: State) {
    const { current, previous } = this.state;
    if (!previous || before.current.name === current.name) return;

    const [from, to] = this.container.current!.children;
    const back = current.depth < previous.depth;
    const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;
    const rtl = getComputedStyle(this.container.current!).direction === "rtl";
    const options = {
      duration: reduced ? 150 : back ? 250 : 300,
      easing: reduced ? "ease" : "cubic-bezier(.4, 0, .2, 1)",
      fill: "both" as const,
    };
    const center = { transform: "none", filter: "none", opacity: 1 };
    const covered = {
      transform: `translate3d(${rtl ? 25 : -25}%,0,0)`,
      filter: "brightness(80%)",
    };
    const outside = { transform: `translate3d(${rtl ? -100 : 100}%,0,0)` };
    const faded = { opacity: 0 };

    function move(page: Element, start: Keyframe, end: Keyframe) {
      // A quick Back can reverse a slide before either page has settled.
      const running = page.getAnimations();
      if (running.length) {
        const { transform, filter, opacity } = getComputedStyle(page);
        start = { transform, filter, opacity };
        for (const animation of running) animation.cancel();
      }
      return page.animate([start, end], options);
    }

    move(from, center, reduced ? faded : back ? outside : covered);
    const entering = move(
      to,
      reduced ? faded : back ? covered : outside,
      center,
    );
    entering.onfinish = () => {
      entering.cancel();
      if (this.state.previous === previous) this.setState({ previous: null });
    };
  }

  render() {
    const { current, previous } = this.state;
    return (
      <div className="pageSlider" ref={this.container}>
        {[previous, current].map(
          (page) =>
            page && (
              <div
                className="sliderPage"
                key={page.name}
                inert={page === previous}
                style={{ zIndex: page.depth }}
              >
                <DepartingPage.Provider value={page === previous}>
                  {page.children}
                </DepartingPage.Provider>
              </div>
            ),
        )}
      </div>
    );
  }
}
