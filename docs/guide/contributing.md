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

`<Diagram name="cluster" />` in a page draws the figure `docs/.vitepress/theme/diagram/figures/cluster.ts`. A figure holds:

- the caption, and a description for screen readers;
- the texts in English, Simplified and Traditional Chinese, so one file serves all three pages;
- two layouts with the position of every box: `wide` for the text column, up to 640 wide, and `narrow` for phones, up to 330 wide.

To add one, copy a figure that looks similar and list it in `figures/index.ts`. Check it in both themes and at phone width.
