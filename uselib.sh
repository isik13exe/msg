# just clone in your project and clean up then use
rm -rf .gi* README.md LICENSE
sed -i '1s/.*/module msg/' go.mod
rm uselib.sh