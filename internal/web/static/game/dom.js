// dom.js — the only place that touches the three vendored libraries directly.
// Everything else imports `html` (htm bound to Preact's h) and the signal
// primitives from here, so there is exactly one htm.bind(h) call.
import { h, render, Fragment } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import htm from "htm";
import { signal, computed, effect, batch, useSignalEffect } from "@preact/signals";

export const html = htm.bind(h);
export {
  h,
  render,
  Fragment,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  signal,
  computed,
  effect,
  batch,
  useSignalEffect,
};
