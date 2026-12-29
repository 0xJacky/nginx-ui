# Contributing

Contributions are what make the open source community such an amazing place to learn, inspire, and create. Any
contributions you make are **greatly appreciated**.

If you have a suggestion that would make this better, please fork the repo and create a pull request. You can also
simply open an issue with the tag "enhancement". Don't forget to give the project a star! Thanks again!

1. Fork the Project
2. Create your Feature Branch (`git checkout -b feature/AmazingFeature`)
3. Commit your Changes (`git commit -m 'Add some AmazingFeature'`)
4. Push to the Branch (`git push origin feature/AmazingFeature`)
5. Open a Pull Request

## Diagrams in the documentation

Diagrams in `docs/` are [Mermaid](https://mermaid.js.org/) flowcharts, which the build turns into SVG. `accTitle` becomes the
caption and `accDescr` describes the diagram to screen readers. The build fails without them. `:::ui` marks Nginx UI.

````md
```mermaid
flowchart LR
  accTitle: Caption
  accDescr: One or two sentences that say what the diagram shows.
  B["Browser"] --> U["Nginx UI"]:::ui
```
````

Keep the diagrams of the English and both Chinese pages the same, and prefer a layout that is not wider than the text.
