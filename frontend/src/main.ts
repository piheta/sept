import { mount } from "svelte";
import "./app.css";
import App from "./App.svelte";
import { isMac, isWindows } from "./lib/platform";

const { classList } = document.documentElement;
classList.toggle("solid", !isMac);
classList.toggle("windows", isWindows);

export default mount(App, { target: document.getElementById("app")! });
