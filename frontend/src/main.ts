import { mount } from "svelte";
import "./app.css";
import App from "./App.svelte";
import { isWindows } from "./lib/platform";

document.documentElement.classList.toggle("windows", isWindows);

export default mount(App, { target: document.getElementById("app")! });
