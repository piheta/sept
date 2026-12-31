import { mount } from "svelte";
import "./app.css";
import App from "./App.svelte";
import ChatWindow from "./components/ChatWindow.svelte";
import { own } from "./lib/own";
import { isMac, isWindows } from "./lib/platform";

const { classList } = document.documentElement;
classList.toggle("solid", !isMac);
classList.toggle("windows", isWindows && !own); // which draws a title bar, see app.css

const target = document.getElementById("app")!;
export default own ? mount(ChatWindow, { target, props: { own } }) : mount(App, { target });
